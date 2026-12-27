/*
 * Native SurfaceFlinger screen capture worker for HONOR DNY-NX9 (Android 16 / API 36).
 *
 * Runs inside a dedicated resident child process (`ninjatap --capture-worker`) that drops
 * from root (uid=0, u:r:ksu:s0) to AID_GRAPHICS (uid=1003, gid=1003). SurfaceFlinger's
 * captureDisplayById checks `uid == AID_GRAPHICS || uid == AID_SYSTEM` before granting
 * `captureSecureLayers = true` (whereas uid=0 alone is rejected with PERMISSION_DENIED).
 *
 * Properties:
 * - Captures FLAG_SECURE windows (`captureSecureLayers = true`) while leaving hardware-
 *   protected DRM surfaces untouched (`allowProtected = false`).
 * - Completely invisible to apps: no VirtualDisplay, no MediaProjection, no MediaStore
 *   writes, no WMS ScreenCaptureCallback / ScreenRecordingCallback triggers, and no
 *   modification of any app's FLAG_SECURE window flags.
 * - Links only public Android NDK libraries (-lbinder_ndk -landroid -lz -ldl) and loads
 *   four platform symbols from libgui/libui/libutils at runtime via dlopen/dlsym.
 */

#define _GNU_SOURCE
#include <android/binder_ibinder.h>
#include <android/binder_parcel.h>
#include <android/hardware_buffer.h>
#include <arpa/inet.h>
#include <dlfcn.h>
#include <errno.h>
#include <pthread.h>
#include <signal.h>
#include <stdatomic.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/prctl.h>
#include <time.h>
#include <unistd.h>
#include <zlib.h>

static const uid_t AID_GRAPHICS = 1003;
static const gid_t AID_GRAPHICS_GID = 1003;
static const uint32_t TX_CAPTURE_DISPLAY_BY_ID = 27; /* BpSurfaceComposer::captureDisplayById */
static const int CAPTURE_TIMEOUT_SECS = 5;
static const int32_t FENCE_TIMEOUT_MS = 3000;

typedef bool (*fn_set_max_threads_t)(uint32_t);
typedef void (*fn_start_pool_t)(void);
typedef AIBinder *(*fn_check_service_t)(const char *);
typedef int32_t (*fn_read_results_t)(void *results, const void *parcel);
typedef int32_t (*fn_fence_wait_t)(void *fence, int32_t timeout_ms);
typedef AHardwareBuffer *(*fn_to_ahb_t)(void *graphic_buffer);
typedef void (*fn_dec_strong_t)(const void *refbase, const void *id);

static fn_check_service_t g_check_service;
static fn_read_results_t g_read_results;
static fn_fence_wait_t g_fence_wait;
static fn_to_ahb_t g_to_ahb;
static fn_dec_strong_t g_dec_strong;
static void *g_results_vtable;

/* Exact layout of android::gui::ScreenCaptureResults on HONOR DNY-NX9 Android 16. */
struct ScreenCaptureResults {
    void *vtable;
    void *buffer;             /* +0x08: sp<GraphicBuffer> */
    void *fence_or_err;       /* +0x10: sp<Fence> (when fence_err_flag == 0) or status_t */
    int32_t fence_err_flag;   /* +0x18: 0 = Fence*, 1 = error status_t */
    int32_t pad1c;
    uint8_t captured_secure;  /* +0x20 */
    uint8_t captured_hdr;     /* +0x21 */
    uint16_t pad22;
    uint32_t dataspace;       /* +0x24 */
    void *optional_gain_map;  /* +0x28: sp<GraphicBuffer> */
    float hdr_sdr_ratio;      /* +0x30 */
    uint8_t extra[32];        /* defensive tail padding */
};

struct CaptureState {
    _Atomic int refs;
    pthread_mutex_t mu;
    pthread_cond_t cv;
    bool done;
    bool abandoned;
    int32_t parcel_status;
    struct ScreenCaptureResults results;
};

static void release_results(struct ScreenCaptureResults *r);

static void capture_state_release(struct CaptureState *st) {
    if (!st) return;
    if (atomic_fetch_sub_explicit(&st->refs, 1, memory_order_acq_rel) == 1) {
        release_results(&st->results);
        pthread_cond_destroy(&st->cv);
        pthread_mutex_destroy(&st->mu);
        free(st);
    }
}

struct ByteBuf {
    uint8_t *data;
    size_t len;
    size_t cap;
};

static bool read_exact(int fd, void *buf, size_t n) {
    uint8_t *p = (uint8_t *)buf;
    size_t got = 0;
    while (got < n) {
        ssize_t r = read(fd, p + got, n - got);
        if (r < 0) {
            if (errno == EINTR) continue;
            return false;
        }
        if (r == 0) return false;
        got += (size_t)r;
    }
    return true;
}

static bool write_all(int fd, const void *buf, size_t n) {
    const uint8_t *p = (const uint8_t *)buf;
    size_t sent = 0;
    while (sent < n) {
        ssize_t w = write(fd, p + sent, n - sent);
        if (w < 0) {
            if (errno == EINTR) continue;
            return false;
        }
        if (w == 0) return false;
        sent += (size_t)w;
    }
    return true;
}

static bool buf_append(struct ByteBuf *b, const void *src, size_t n) {
    if (n == 0) return true;
    if (b->len + n > b->cap) {
        size_t ncap = b->cap ? b->cap * 2 : 512 * 1024;
        while (ncap < b->len + n) ncap *= 2;
        uint8_t *nd = (uint8_t *)realloc(b->data, ncap);
        if (!nd) return false;
        b->data = nd;
        b->cap = ncap;
    }
    memcpy(b->data + b->len, src, n);
    b->len += n;
    return true;
}

static void release_fence(void *fence) {
    if (!fence) return;
    /* LightRefBase<Fence>::mCount is int32_t at +0x8; deleting destructor at vtable[3]. */
    _Atomic int32_t *count = (_Atomic int32_t *)((uint8_t *)fence + 8);
    if (atomic_fetch_sub_explicit(count, 1, memory_order_acq_rel) == 1) {
        void **vtable = *(void ***)fence;
        typedef void (*dtor_fn)(void *);
        ((dtor_fn)vtable[3])(fence);
    }
}

static void release_results(struct ScreenCaptureResults *r) {
    if (r->buffer) {
        g_dec_strong(r->buffer, &r->buffer);
        r->buffer = NULL;
    }
    if (r->fence_err_flag == 0 && r->fence_or_err) {
        release_fence(r->fence_or_err);
        r->fence_or_err = NULL;
    }
    if (r->optional_gain_map) {
        g_dec_strong(r->optional_gain_map, &r->optional_gain_map);
        r->optional_gain_map = NULL;
    }
}

static binder_status_t dummy_on_transact(
    AIBinder *b, transaction_code_t c, const AParcel *i, AParcel *o
) {
    (void)b;
    (void)c;
    (void)i;
    (void)o;
    return STATUS_UNKNOWN_TRANSACTION;
}

static void *identity_on_create(void *args) { return args; }
static void noop_on_destroy(void *userData) { (void)userData; }
static void listener_on_destroy(void *userData) {
    capture_state_release((struct CaptureState *)userData);
}

static binder_status_t listener_on_transact(
    AIBinder *binder,
    transaction_code_t code,
    const AParcel *in,
    AParcel *out
) {
    (void)out;
    struct CaptureState *st = (struct CaptureState *)AIBinder_getUserData(binder);
    if (!st || code != FIRST_CALL_TRANSACTION) {
        return STATUS_UNKNOWN_TRANSACTION;
    }
    int32_t non_null = 0;
    binder_status_t bst = AParcel_readInt32(in, &non_null);
    if (bst != STATUS_OK || non_null == 0) {
        pthread_mutex_lock(&st->mu);
        if (!st->abandoned) {
            st->parcel_status = (bst != STATUS_OK) ? bst : -1;
            st->done = true;
            pthread_cond_signal(&st->cv);
        }
        pthread_mutex_unlock(&st->mu);
        return STATUS_OK;
    }
    /* In Android 16 libbinder_ndk.so, AParcel holds android::Parcel* at offset +0x8. */
    const void *cpp_parcel = *(const void *const *)((const uint8_t *)in + 8);
    struct ScreenCaptureResults tmp;
    memset(&tmp, 0, sizeof(tmp));
    tmp.vtable = (uint8_t *)g_results_vtable + 0x10;
    tmp.dataspace = 0x08810000; /* ui::Dataspace::V0_SRGB */
    tmp.hdr_sdr_ratio = 1.0f;

    int32_t rc = g_read_results(&tmp, cpp_parcel);
    pthread_mutex_lock(&st->mu);
    if (!st->abandoned) {
        st->results = tmp;
        st->parcel_status = rc;
        st->done = true;
        pthread_cond_signal(&st->cv);
    } else {
        release_results(&tmp);
    }
    pthread_mutex_unlock(&st->mu);
    return STATUS_OK;
}

static void write_arect_zero(AParcel *p) {
    int32_t start = AParcel_getDataPosition(p);
    AParcel_writeInt32(p, 0);
    AParcel_writeInt32(p, 0);
    AParcel_writeInt32(p, 0);
    AParcel_writeInt32(p, 0);
    AParcel_writeInt32(p, 0);
    int32_t end = AParcel_getDataPosition(p);
    AParcel_setDataPosition(p, start);
    AParcel_writeInt32(p, end - start);
    AParcel_setDataPosition(p, end);
}

static void write_hn_blur_zero(AParcel *p) {
    int32_t start = AParcel_getDataPosition(p);
    AParcel_writeInt32(p, 0);
    AParcel_writeFloat(p, 0.0f);
    AParcel_writeInt64(p, 0);
    AParcel_writeInt64(p, 0);
    AParcel_writeInt64(p, 0);
    AParcel_writeInt64(p, 0);
    AParcel_writeFloat(p, 0.0f);
    AParcel_writeFloat(p, 0.0f);
    AParcel_writeFloat(p, 0.0f);
    AParcel_writeInt32(p, 0);
    AParcel_writeInt32(p, 0);
    int32_t end = AParcel_getDataPosition(p);
    AParcel_setDataPosition(p, start);
    AParcel_writeInt32(p, end - start);
    AParcel_setDataPosition(p, end);
}

static void write_ahdr_default(AParcel *p) {
    int32_t start = AParcel_getDataPosition(p);
    AParcel_writeInt32(p, 0);
    AParcel_writeBool(p, true);
    AParcel_writeBool(p, false);
    int32_t end = AParcel_getDataPosition(p);
    AParcel_setDataPosition(p, start);
    AParcel_writeInt32(p, end - start);
    AParcel_setDataPosition(p, end);
}

static void write_capture_args(AParcel *p, bool capture_secure) {
    AParcel_writeInt32(p, 1); /* non-null CaptureArgs parcelable */
    int32_t start = AParcel_getDataPosition(p);
    AParcel_writeInt32(p, 0); /* size placeholder */
    AParcel_writeInt32(p, 1); /* PIXEL_FORMAT_RGBA_8888 */
    AParcel_writeInt32(p, 1); /* non-null ARect sourceCrop */
    write_arect_zero(p);
    AParcel_writeFloat(p, 1.0f);          /* frameScaleX */
    AParcel_writeFloat(p, 1.0f);          /* frameScaleY */
    AParcel_writeBool(p, capture_secure); /* captureSecureLayers */
    AParcel_writeInt32(p, -1);            /* uid = -1 (all) */
    AParcel_writeInt32(p, 0);             /* dataspace = UNKNOWN */
    AParcel_writeBool(p, false);          /* allowProtected = false (skip DRM) */
    AParcel_writeBool(p, false);          /* grayscale = false */
    AParcel_writeInt32(p, 0);             /* excludeHandles vector length = 0 */
    AParcel_writeBool(p, false);          /* hintForSeamlessTransition */
    AParcel_writeBool(p, false);          /* preserveDisplayColors */
    AParcel_writeBool(p, false);          /* trailing bool (+0x5a) */
    AParcel_writeInt32(p, 1);             /* non-null AHnStaticBlurParams */
    write_hn_blur_zero(p);
    AParcel_writeInt32(p, 1);             /* non-null AHdrCaptureArgs */
    write_ahdr_default(p);
    AParcel_writeInt32(p, 0);             /* trailing int32 (+0xe0) */

    int32_t end = AParcel_getDataPosition(p);
    AParcel_setDataPosition(p, start);
    AParcel_writeInt32(p, end - start);
    AParcel_setDataPosition(p, end);
}

static bool png_write_chunk(struct ByteBuf *out, const char type[4], const uint8_t *data, uint32_t len) {
    uint32_t be_len = htonl(len);
    if (!buf_append(out, &be_len, 4)) return false;
    if (!buf_append(out, type, 4)) return false;
    if (len && !buf_append(out, data, len)) return false;
    uLong crc = crc32(0L, Z_NULL, 0);
    crc = crc32(crc, (const Bytef *)type, 4);
    if (len) crc = crc32(crc, data, len);
    uint32_t be_crc = htonl((uint32_t)crc);
    return buf_append(out, &be_crc, 4);
}

static bool encode_rgba_to_png(
    const uint8_t *rgba,
    uint32_t width,
    uint32_t height,
    uint32_t stride,
    struct ByteBuf *out,
    struct ByteBuf *idat,
    uint8_t **row_buf_ptr,
    size_t *row_cap_ptr
) {
    static const uint8_t sig[8] = {137, 80, 78, 71, 13, 10, 26, 10};
    out->len = 0;
    idat->len = 0;

    if (!buf_append(out, sig, 8)) return false;

    uint8_t ihdr[13];
    uint32_t bw = htonl(width);
    uint32_t bh = htonl(height);
    memcpy(ihdr, &bw, 4);
    memcpy(ihdr + 4, &bh, 4);
    ihdr[8] = 8;  /* 8-bit depth */
    ihdr[9] = 2;  /* RGB24 (display framebuffer is opaque) */
    ihdr[10] = 0; /* deflate */
    ihdr[11] = 0; /* adaptive filtering */
    ihdr[12] = 0; /* non-interlaced */
    if (!png_write_chunk(out, "IHDR", ihdr, 13)) return false;

    size_t row_bytes = (size_t)width * 3 + 1;
    if (*row_cap_ptr < row_bytes) {
        uint8_t *nb = (uint8_t *)realloc(*row_buf_ptr, row_bytes);
        if (!nb) return false;
        *row_buf_ptr = nb;
        *row_cap_ptr = row_bytes;
    }
    uint8_t *row_buf = *row_buf_ptr;

    z_stream zs;
    memset(&zs, 0, sizeof(zs));
    /* Sub filter + Z_RLE at level 1 gives ~25ms encode and smaller PNGs than screencap. */
    if (deflateInit2(&zs, 1, Z_DEFLATED, 15, 8, Z_RLE) != Z_OK) {
        return false;
    }

    uint8_t zout[65536];
    bool ok = true;
    for (uint32_t y = 0; y < height && ok; y++) {
        const uint8_t *src = rgba + (size_t)y * stride * 4;
        row_buf[0] = 1; /* PNG Sub filter */
        uint8_t pr = 0, pg = 0, pb = 0;
        uint8_t *dst = row_buf + 1;
        for (uint32_t x = 0; x < width; x++) {
            uint8_t r = src[0], g = src[1], b = src[2];
            dst[0] = (uint8_t)(r - pr);
            dst[1] = (uint8_t)(g - pg);
            dst[2] = (uint8_t)(b - pb);
            pr = r;
            pg = g;
            pb = b;
            src += 4;
            dst += 3;
        }
        zs.next_in = row_buf;
        zs.avail_in = (uInt)row_bytes;
        int flush = (y + 1 == height) ? Z_FINISH : Z_NO_FLUSH;
        do {
            zs.next_out = zout;
            zs.avail_out = sizeof(zout);
            int zrc = deflate(&zs, flush);
            if (zrc == Z_STREAM_ERROR) {
                ok = false;
                break;
            }
            size_t produced = sizeof(zout) - zs.avail_out;
            if (produced && !buf_append(idat, zout, produced)) {
                ok = false;
                break;
            }
        } while (zs.avail_out == 0 || (flush == Z_FINISH && zs.avail_in > 0));
    }

    deflateEnd(&zs);
    if (ok) ok = png_write_chunk(out, "IDAT", idat->data, (uint32_t)idat->len);
    if (ok) ok = png_write_chunk(out, "IEND", NULL, 0);
    return ok;
}

static AIBinder *connect_surfaceflinger(AIBinder_Class *sf_cls) {
    AIBinder *sf = g_check_service("SurfaceFlingerAIDL");
    if (!sf) return NULL;
    if (!AIBinder_associateClass(sf, sf_cls)) {
        AIBinder_decStrong(sf);
        return NULL;
    }
    return sf;
}

static bool send_response(uint32_t status, const uint8_t *png, uint32_t len) {
    uint32_t header[2];
    header[0] = htonl(status);
    header[1] = htonl(len);
    if (!write_all(STDOUT_FILENO, header, sizeof(header))) return false;
    if (len > 0 && !write_all(STDOUT_FILENO, png, len)) return false;
    return true;
}

int ninjatap_capture_worker_main(int64_t display_id, int32_t expected_ppid) {
    signal(SIGPIPE, SIG_IGN);

    /*
     * Drop credentials BEFORE PR_SET_PDEATHSIG: Linux clears pdeath_signal on
     * effective UID/GID changes. The parent spawns this worker from a permanent
     * supervisor thread (never an ephemeral Tokio blocking thread), so SIGTERM
     * fires strictly when the parent process exits or dies.
     */
    if (getuid() == 0) {
        if (setresgid(AID_GRAPHICS_GID, AID_GRAPHICS_GID, AID_GRAPHICS_GID) != 0 ||
            setresuid(AID_GRAPHICS, AID_GRAPHICS, AID_GRAPHICS) != 0) {
            fprintf(stderr, "capture-worker: setresuid(1003) failed: %s\n", strerror(errno));
            return 1;
        }
    } else if (getuid() != AID_GRAPHICS && getuid() != 1000) {
        fprintf(stderr, "capture-worker: requires uid 0, 1000, or 1003 (got %d)\n", getuid());
        return 1;
    }

    if (prctl(PR_SET_PDEATHSIG, SIGTERM) != 0) {
        fprintf(stderr, "capture-worker: prctl(PR_SET_PDEATHSIG) failed: %s\n", strerror(errno));
        return 1;
    }
    pid_t ppid = getppid();
    if ((expected_ppid > 0 && ppid != (pid_t)expected_ppid) || ppid == 1) {
        return 1;
    }

    void *libbinder_ndk = dlopen("/system/lib64/libbinder_ndk.so", RTLD_NOW);
    void *libgui = dlopen("/system/lib64/libgui.so", RTLD_NOW);
    void *libui = dlopen("/system/lib64/libui.so", RTLD_NOW);
    void *libutils = dlopen("/system/lib64/libutils.so", RTLD_NOW);
    if (!libbinder_ndk || !libgui || !libui || !libutils) {
        fprintf(stderr, "capture-worker: dlopen failed: %s\n", dlerror());
        return 1;
    }

    fn_set_max_threads_t set_max_threads =
        (fn_set_max_threads_t)dlsym(libbinder_ndk, "ABinderProcess_setThreadPoolMaxThreadCount");
    fn_start_pool_t start_pool =
        (fn_start_pool_t)dlsym(libbinder_ndk, "ABinderProcess_startThreadPool");
    g_check_service =
        (fn_check_service_t)dlsym(libbinder_ndk, "AServiceManager_checkService");
    g_read_results =
        (fn_read_results_t)dlsym(libgui, "_ZN7android3gui20ScreenCaptureResults14readFromParcelEPKNS_6ParcelE");
    g_results_vtable = dlsym(libgui, "_ZTVN7android3gui20ScreenCaptureResultsE");
    g_fence_wait =
        (fn_fence_wait_t)dlsym(libui, "_ZN7android5Fence4waitEi");
    g_to_ahb =
        (fn_to_ahb_t)dlsym(libui, "_ZN7android13GraphicBuffer17toAHardwareBufferEv");
    g_dec_strong =
        (fn_dec_strong_t)dlsym(libutils, "_ZNK7android7RefBase9decStrongEPKv");

    if (!set_max_threads || !start_pool || !g_check_service || !g_read_results ||
        !g_results_vtable || !g_fence_wait || !g_to_ahb || !g_dec_strong) {
        fprintf(stderr, "capture-worker: missing platform symbol\n");
        return 1;
    }

    set_max_threads(1);
    start_pool();

    AIBinder_Class *sf_cls = AIBinder_Class_define(
        "android.gui.ISurfaceComposer", identity_on_create, noop_on_destroy, dummy_on_transact);
    AIBinder_Class *lis_cls = AIBinder_Class_define(
        "android.gui.IScreenCaptureListener", identity_on_create, listener_on_destroy, listener_on_transact);
    if (!sf_cls || !lis_cls) {
        fprintf(stderr, "capture-worker: AIBinder_Class_define failed\n");
        return 1;
    }

    AIBinder *sf = connect_surfaceflinger(sf_cls);
    if (!sf) {
        fprintf(stderr, "capture-worker: SurfaceFlingerAIDL unavailable\n");
        return 1;
    }

    static const char READY_MAGIC[4] = {'N', 'T', 'R', '1'};
    if (!write_all(STDOUT_FILENO, READY_MAGIC, sizeof(READY_MAGIC))) {
        AIBinder_decStrong(sf);
        return 1;
    }

    struct ByteBuf png = {0};
    struct ByteBuf idat = {0};
    uint8_t *row_buf = NULL;
    size_t row_cap = 0;

    uint8_t cmd = 0;
    while (read_exact(STDIN_FILENO, &cmd, 1)) {
        if (cmd == 'Q') {
            break;
        }
        if (cmd != 'C') {
            if (!send_response(1, NULL, 0)) break;
            continue;
        }

        if (!sf || !AIBinder_isAlive(sf)) {
            if (sf) AIBinder_decStrong(sf);
            sf = connect_surfaceflinger(sf_cls);
            if (!sf) {
                fprintf(stderr, "capture-worker: SurfaceFlingerAIDL reconnect failed\n");
                if (!send_response(2, NULL, 0)) break;
                continue;
            }
        }

        struct CaptureState *st = (struct CaptureState *)calloc(1, sizeof(*st));
        if (!st) {
            if (!send_response(9, NULL, 0)) break;
            continue;
        }
        atomic_init(&st->refs, 2); /* 1 for this thread, 1 for listener_on_destroy */
        pthread_mutex_init(&st->mu, NULL);
        pthread_cond_init(&st->cv, NULL);

        AIBinder *listener = AIBinder_new(lis_cls, st);
        AParcel *in = NULL;
        AParcel *out = NULL;
        binder_status_t bst = AIBinder_prepareTransaction(sf, &in);
        if (bst == STATUS_OK) {
            AParcel_writeInt64(in, display_id);
            write_capture_args(in, true);
            AParcel_writeStrongBinder(in, listener);
            bst = AIBinder_transact(sf, TX_CAPTURE_DISPLAY_BY_ID, &in, &out, FLAG_ONEWAY);
            if (out) AParcel_delete(out);
        }

        if (bst != STATUS_OK) {
            fprintf(stderr, "capture-worker: transact failed (%d)\n", bst);
            pthread_mutex_lock(&st->mu);
            st->abandoned = true;
            pthread_mutex_unlock(&st->mu);
            AIBinder_decStrong(listener);
            capture_state_release(st);
            if (!send_response(3, NULL, 0)) break;
            continue;
        }

        struct timespec deadline;
        clock_gettime(CLOCK_REALTIME, &deadline);
        deadline.tv_sec += CAPTURE_TIMEOUT_SECS;

        pthread_mutex_lock(&st->mu);
        while (!st->done) {
            if (pthread_cond_timedwait(&st->cv, &st->mu, &deadline) != 0) {
                st->abandoned = true;
                break;
            }
        }
        bool done = st->done;
        pthread_mutex_unlock(&st->mu);

        uint32_t status = 0;
        if (!done) {
            fprintf(stderr, "capture-worker: timed out waiting for SurfaceFlinger\n");
            status = 4;
        } else if (st->parcel_status != 0 || st->results.fence_err_flag != 0 || !st->results.buffer) {
            int32_t ferr = st->results.fence_err_flag ? (int32_t)(intptr_t)st->results.fence_or_err : 0;
            fprintf(stderr, "capture-worker: capture failed (parcel=%d fence_err=%d)\n",
                    st->parcel_status, ferr);
            status = 5;
        } else {
            int32_t fw = 0;
            if (st->results.fence_or_err) {
                fw = g_fence_wait(st->results.fence_or_err, FENCE_TIMEOUT_MS);
            }
            if (fw != 0) {
                fprintf(stderr, "capture-worker: fence wait failed/timed out (%d)\n", fw);
                status = 10;
            } else {
                AHardwareBuffer *ahb = g_to_ahb(st->results.buffer);
                AHardwareBuffer_Desc desc;
                memset(&desc, 0, sizeof(desc));
                AHardwareBuffer_describe(ahb, &desc);
                bool format_ok = (desc.format == AHARDWAREBUFFER_FORMAT_R8G8B8A8_UNORM ||
                                  desc.format == AHARDWAREBUFFER_FORMAT_R8G8B8X8_UNORM);
                if (!format_ok || desc.width == 0 || desc.height == 0 || desc.stride < desc.width) {
                    fprintf(stderr, "capture-worker: unsupported buffer %ux%u stride=%u format=%u\n",
                            desc.width, desc.height, desc.stride, desc.format);
                    status = 6;
                } else {
                    void *pixels = NULL;
                    int lrc = AHardwareBuffer_lock(
                        ahb, AHARDWAREBUFFER_USAGE_CPU_READ_OFTEN, -1, NULL, &pixels);
                    if (lrc != 0 || !pixels) {
                        fprintf(stderr, "capture-worker: AHardwareBuffer_lock failed (%d)\n", lrc);
                        status = 7;
                    } else {
                        if (!encode_rgba_to_png(
                                (const uint8_t *)pixels, desc.width, desc.height, desc.stride,
                                &png, &idat, &row_buf, &row_cap)) {
                            fprintf(stderr, "capture-worker: PNG encode failed\n");
                            status = 8;
                        }
                        AHardwareBuffer_unlock(ahb, NULL);
                    }
                }
            }
        }

        AIBinder_decStrong(listener);
        capture_state_release(st);

        if (status == 0 && png.len <= UINT32_MAX) {
            if (!send_response(0, png.data, (uint32_t)png.len)) break;
        } else {
            if (!send_response(status ? status : 9, NULL, 0)) break;
        }
    }

    free(row_buf);
    free(idat.data);
    free(png.data);
    if (sf) AIBinder_decStrong(sf);
    return 0;
}
