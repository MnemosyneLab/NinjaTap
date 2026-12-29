package com.ninjatap.observer;

import android.annotation.SuppressLint;
import android.app.ActivityManager;
import android.os.Debug;
import android.system.ErrnoException;
import android.system.Os;
import android.system.OsConstants;
import android.system.StructUtsname;
import android.view.Display;
import android.view.MotionEvent;
import android.view.View;
import android.view.WindowManager;
import android.view.accessibility.AccessibilityManager;

import java.io.BufferedReader;
import java.io.File;
import java.io.FileReader;
import java.lang.reflect.Field;
import java.lang.reflect.Method;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;

/**
 * Non-SDK / reflection and app-sandbox Linux procfs probes.
 * Uses no root and no exploits; honestly reports whether each hidden interface
 * is accessible, blocked by Android's non-SDK greylist/blacklist, or errored.
 */
@SuppressLint({"PrivateApi", "DiscouragedPrivateApi"})
final class PrivateProbe {
    private static final String[] SYSTEM_PROPS = {
        "ro.debuggable",
        "ro.secure",
        "ro.build.type",
        "ro.build.tags",
        "ro.boot.verifiedbootstate",
        "ro.boot.flash.locked",
        "ro.boot.vbmeta.device_state",
        "ro.boot.warranty_bit",
        "sys.oem_unlock_allowed",
        "ro.crypto.state",
        "init.svc.adbd",
        "service.adb.root",
        "sys.usb.state",
        "sys.usb.config",
        "persist.sys.usb.config",
        "ro.kernel.qemu",
        "ro.hardware"
    };

    private static final String[] SENSITIVE_PATHS = {
        "/system/bin/su",
        "/system/xbin/su",
        "/sbin/su",
        "/vendor/bin/su",
        "/product/bin/su",
        "/odm/bin/su",
        "/system/bin/.ext/.su",
        "/data/local/tmp/su",
        "/data/adb",
        "/data/adb/ksu",
        "/data/adb/magisk",
        "/system/app/Superuser.apk"
    };

    private static final String[] HOOK_MARKERS = {
        "frida", "gadget", "xposed", "lsposed", "edxposed",
        "substrate", "zygisk", "riru", "magisk", "kernelsu", "apatch", "dobby"
    };

    private static final String[] MOUNT_MARKERS = {
        "magisk", "ksu", "kernelsu", "apatch", "debug_ramdisk", "/data/adb"
    };

    private static final String[] BINDER_SERVICES = {
        "input", "accessibility", "SurfaceFlinger", "display", "media_projection", "adb"
    };

    private static Method sysPropGet;
    private static boolean sysPropResolved;
    private static Method motionGetDisplayId;
    private static Method motionIsTainted;
    private static boolean motionResolved;

    static String systemProperty(String key) {
        if (!sysPropResolved) {
            sysPropResolved = true;
            try {
                Class<?> cls = Class.forName("android.os.SystemProperties");
                sysPropGet = cls.getMethod("get", String.class, String.class);
            } catch (Throwable ignored) {
                sysPropGet = null;
            }
        }
        if (sysPropGet == null) return null;
        try {
            Object val = sysPropGet.invoke(null, key, "");
            return val == null ? "" : val.toString();
        } catch (Throwable ignored) {
            return null;
        }
    }

    static Map<String, String> systemProperties() {
        Map<String, String> out = new LinkedHashMap<>();
        String probe = systemProperty("ro.build.type");
        if (probe == null) {
            out.put("_status", "blocked");
            return out;
        }
        out.put("_status", "ok");
        for (String key : SYSTEM_PROPS) {
            String val = systemProperty(key);
            if (val != null && !val.isEmpty()) out.put(key, val);
        }
        return out;
    }

    /** Hidden Display.getDisplayInfo(DisplayInfo) reflection to inspect virtual display owner/type. */
    static Map<String, Object> displayInfo(Display display) {
        Map<String, Object> out = new LinkedHashMap<>();
        try {
            Class<?> infoClass = Class.forName("android.view.DisplayInfo");
            Object info = infoClass.getDeclaredConstructor().newInstance();
            Method getInfo = Display.class.getMethod("getDisplayInfo", infoClass);
            Boolean ok = (Boolean) getInfo.invoke(display, info);
            out.put("status", Boolean.TRUE.equals(ok) ? "ok" : "false");
            out.put("type", readField(info, "type"));
            out.put("ownerPackage", readField(info, "ownerPackageName"));
            out.put("ownerUid", readField(info, "ownerUid"));
            out.put("layerStack", readField(info, "layerStack"));
            out.put("flags", readField(info, "flags"));
        } catch (NoSuchMethodException | ClassNotFoundException | IllegalAccessException e) {
            out.put("status", "blocked");
        } catch (Throwable t) {
            out.put("status", "error:" + t.getClass().getSimpleName());
        }
        return out;
    }

    /** WindowManagerGlobal.getInstance().getViewRootNames() to inspect attached roots in our process. */
    static Map<String, Object> windowManagerRoots() {
        Map<String, Object> out = new LinkedHashMap<>();
        try {
            Class<?> wmg = Class.forName("android.view.WindowManagerGlobal");
            Object instance = wmg.getMethod("getInstance").invoke(null);
            String[] names = (String[]) wmg.getMethod("getViewRootNames").invoke(instance);
            out.put("status", "ok");
            out.put("count", names == null ? 0 : names.length);
            if (names != null) {
                List<String> list = new ArrayList<>();
                for (String n : names) list.add(n);
                out.put("roots", String.join("; ", list));
            }
        } catch (NoSuchMethodException | ClassNotFoundException | IllegalAccessException e) {
            out.put("status", "blocked");
        } catch (Throwable t) {
            out.put("status", "error:" + t.getClass().getSimpleName());
        }
        return out;
    }

    /** Inspect ViewRootImpl attached to our root view to verify window flags & surface integrity. */
    static Map<String, Object> viewRootFlags(View view) {
        Map<String, Object> out = new LinkedHashMap<>();
        if (view == null) {
            out.put("status", "noView");
            return out;
        }
        try {
            Method getRoot = View.class.getMethod("getViewRootImpl");
            Object root = getRoot.invoke(view);
            if (root == null) {
                out.put("status", "detached");
                return out;
            }
            out.put("status", "ok");
            Object attrs = readField(root, "mWindowAttributes");
            if (attrs instanceof WindowManager.LayoutParams lp) {
                out.put("flags", lp.flags);
                out.put("secureFlag", (lp.flags & WindowManager.LayoutParams.FLAG_SECURE) != 0);
                out.put("type", lp.type);
            }
            Object stopped = readField(root, "mStopped");
            if (stopped != null) out.put("stopped", stopped);
        } catch (NoSuchMethodException | IllegalAccessException e) {
            out.put("status", "blocked");
        } catch (Throwable t) {
            out.put("status", "error:" + t.getClass().getSimpleName());
        }
        return out;
    }

    /** Inspect AccessibilityManager private state (e.g. mIsEnabled / isUiAutomationEnabled). */
    static Map<String, Object> accessibilityPrivate(AccessibilityManager manager) {
        Map<String, Object> out = new LinkedHashMap<>();
        if (manager == null) {
            out.put("status", "null");
            return out;
        }
        boolean any = false;
        try {
            Method m = AccessibilityManager.class.getMethod("isUiAutomationEnabled");
            out.put("isUiAutomationEnabled", m.invoke(manager));
            any = true;
        } catch (Throwable ignored) {
            out.put("isUiAutomationEnabled", "blocked");
        }
        Object enabledField = readField(manager, "mIsEnabled");
        if (enabledField != null) {
            out.put("mIsEnabled", enabledField);
            any = true;
        }
        Object relevant = readField(manager, "mRelevantEventTypes");
        if (relevant != null) {
            out.put("mRelevantEventTypes", relevant);
            any = true;
        }
        out.put("status", any ? "ok" : "blocked");
        return out;
    }

    /** Check ServiceManager.checkService visibility from app sandbox. */
    static Map<String, String> binderServices() {
        Map<String, String> out = new LinkedHashMap<>();
        try {
            Class<?> sm = Class.forName("android.os.ServiceManager");
            Method check = sm.getMethod("checkService", String.class);
            out.put("_status", "ok");
            for (String svc : BINDER_SERVICES) {
                try {
                    Object binder = check.invoke(null, svc);
                    out.put(svc, binder != null ? "visible" : "null");
                } catch (Throwable t) {
                    out.put(svc, "denied");
                }
            }
        } catch (NoSuchMethodException | ClassNotFoundException e) {
            out.put("_status", "blocked");
        } catch (Throwable t) {
            out.put("_status", "error:" + t.getClass().getSimpleName());
        }
        return out;
    }

    /** Read MotionEvent hidden displayId & isTainted without throwing. */
    static Integer motionDisplayId(MotionEvent e) {
        resolveMotionMethods();
        if (motionGetDisplayId == null) return null;
        try {
            Object v = motionGetDisplayId.invoke(e);
            return v instanceof Integer i ? i : null;
        } catch (Throwable ignored) {
            return null;
        }
    }

    static Boolean motionIsTainted(MotionEvent e) {
        resolveMotionMethods();
        if (motionIsTainted == null) return null;
        try {
            Object v = motionIsTainted.invoke(e);
            return v instanceof Boolean b ? b : null;
        } catch (Throwable ignored) {
            return null;
        }
    }

    private static void resolveMotionMethods() {
        if (motionResolved) return;
        motionResolved = true;
        try {
            motionGetDisplayId = MotionEvent.class.getMethod("getDisplayId");
        } catch (Throwable ignored) {
        }
        try {
            motionIsTainted = MotionEvent.class.getMethod("isTainted");
        } catch (Throwable ignored) {
        }
    }

    /** Inspect own process /proc/self/*, Os.uname(), stat errno distinction, and runtime debug flags. */
    static Map<String, Object> sandboxAudit() {
        Map<String, Object> out = new LinkedHashMap<>();
        // Kernel uname
        try {
            StructUtsname u = Os.uname();
            out.put("kernelRelease", u.release);
            out.put("kernelVersion", u.version);
            String combined = (u.release + " " + u.version).toLowerCase(Locale.ROOT);
            out.put("kernelKsuHint", combined.contains("ksu") || combined.contains("kernelsu")
                    || combined.contains("magisk") || combined.contains("apatch"));
        } catch (Throwable t) {
            out.put("kernelRelease", "error:" + t.getClass().getSimpleName());
        }

        // /proc/self/status
        Map<String, String> procStatus = readProcStatus();
        out.put("tracerPid", procStatus.getOrDefault("TracerPid", "n/a"));
        out.put("seccomp", procStatus.getOrDefault("Seccomp", "n/a"));
        out.put("threads", procStatus.getOrDefault("Threads", "n/a"));

        // SELinux context
        out.put("selinuxContext", readFirstLine("/proc/self/attr/current"));

        // Runtime debug & harness checks
        out.put("debuggerConnected", Debug.isDebuggerConnected());
        out.put("waitingForDebugger", Debug.waitingForDebugger());
        out.put("testHarness", android.os.Build.VERSION.SDK_INT >= 29 && ActivityManager.isRunningInUserTestHarness());
        out.put("userAMonkey", ActivityManager.isUserAMonkey());

        // /proc/self/maps scan
        MapsScan maps = scanProcMaps();
        out.put("mapsStatus", maps.status);
        out.put("mapsHookHits", String.join(",", maps.hits));
        out.put("mapsAnonRwx", maps.anonRwxCount);

        // /proc/self/mountinfo scan
        MountScan mounts = scanMounts();
        out.put("mountsStatus", mounts.status);
        out.put("mountsHits", String.join(",", mounts.hits));
        out.put("overlaySystemMounts", mounts.overlaySystemCount);
        out.put("suspiciousOverlayMounts", mounts.suspiciousOverlayCount);

        // /proc/net/tcp readability check
        out.put("procNetTcp", checkReadable("/proc/net/tcp"));
        out.put("procNetUnix", checkReadable("/proc/net/unix"));

        // Path stat errno probe (exists vs EACCES vs ENOENT)
        List<String> existingPaths = new ArrayList<>();
        List<String> eaccesPaths = new ArrayList<>();
        for (String path : SENSITIVE_PATHS) {
            String state = statPath(path);
            if ("exists".equals(state)) existingPaths.add(path);
            else if ("eacces".equals(state)) eaccesPaths.add(path);
        }
        out.put("pathsExists", String.join(",", existingPaths));
        out.put("pathsEacces", String.join(",", eaccesPaths));

        // Stack trace hook check
        out.put("stackHookHit", checkStackForHooks());
        return out;
    }

    static String statPath(String path) {
        try {
            Os.stat(path);
            return "exists";
        } catch (ErrnoException e) {
            if (e.errno == OsConstants.EACCES || e.errno == OsConstants.EPERM) return "eacces";
            if (e.errno == OsConstants.ENOENT || e.errno == OsConstants.ENOTDIR) return "enoent";
            return "errno:" + e.errno;
        } catch (Throwable t) {
            return new File(path).exists() ? "exists" : "error";
        }
    }

    private static String checkReadable(String path) {
        try (BufferedReader r = new BufferedReader(new FileReader(path))) {
            int lines = 0;
            while (r.readLine() != null) lines++;
            return "readable:" + lines;
        } catch (Throwable t) {
            return "denied";
        }
    }

    private static String readFirstLine(String path) {
        try (BufferedReader r = new BufferedReader(new FileReader(path))) {
            String line = r.readLine();
            return line == null ? "" : line.replace("\0", "").trim();
        } catch (Throwable t) {
            return "denied";
        }
    }

    private static Map<String, String> readProcStatus() {
        Map<String, String> out = new LinkedHashMap<>();
        try (BufferedReader r = new BufferedReader(new FileReader("/proc/self/status"))) {
            String line;
            while ((line = r.readLine()) != null) {
                int colon = line.indexOf(':');
                if (colon > 0) {
                    String key = line.substring(0, colon).trim();
                    if (key.equals("TracerPid") || key.equals("Seccomp") || key.equals("Threads")) {
                        out.put(key, line.substring(colon + 1).trim());
                    }
                }
            }
        } catch (Throwable ignored) {
        }
        return out;
    }

    private static final class MapsScan {
        String status = "ok";
        final List<String> hits = new ArrayList<>();
        int anonRwxCount;
    }

    private static MapsScan scanProcMaps() {
        MapsScan scan = new MapsScan();
        try (BufferedReader r = new BufferedReader(new FileReader("/proc/self/maps"))) {
            String line;
            while ((line = r.readLine()) != null) {
                String lower = line.toLowerCase(Locale.ROOT);
                for (String marker : HOOK_MARKERS) {
                    if (lower.contains(marker) && !scan.hits.contains(marker)) {
                        scan.hits.add(marker);
                    }
                }
                if (line.contains(" rwxp ") && !line.contains("/")) {
                    scan.anonRwxCount++;
                }
            }
        } catch (Throwable t) {
            scan.status = "denied";
        }
        return scan;
    }

    private static final class MountScan {
        String status = "ok";
        final List<String> hits = new ArrayList<>();
        int overlaySystemCount;
        int suspiciousOverlayCount;
    }

    private static MountScan scanMounts() {
        MountScan scan = new MountScan();
        String path = new File("/proc/self/mountinfo").canRead() ? "/proc/self/mountinfo" : "/proc/self/mounts";
        try (BufferedReader r = new BufferedReader(new FileReader(path))) {
            String line;
            while ((line = r.readLine()) != null) {
                String lower = line.toLowerCase(Locale.ROOT);
                for (String marker : MOUNT_MARKERS) {
                    if (lower.contains(marker) && !scan.hits.contains(marker)) {
                        scan.hits.add(marker);
                    }
                }
                if (lower.contains(" overlay ")
                        && (lower.contains(" /system") || lower.contains(" /vendor")
                        || lower.contains(" /product") || lower.contains(" /odm"))) {
                    scan.overlaySystemCount++;
                    if (lower.contains("upperdir=") || lower.contains("/data/") || lower.contains(" rw,")) {
                        scan.suspiciousOverlayCount++;
                    }
                }
            }
        } catch (Throwable t) {
            scan.status = "denied";
        }
        return scan;
    }

    private static boolean checkStackForHooks() {
        try {
            throw new Exception("probe");
        } catch (Exception e) {
            for (StackTraceElement el : e.getStackTrace()) {
                String cls = el.getClassName().toLowerCase(Locale.ROOT);
                if (cls.contains("xposed") || cls.contains("lsposed")
                        || cls.contains("substrate") || cls.contains("frida")) {
                    return true;
                }
            }
            return false;
        }
    }

    private static Object readField(Object target, String name) {
        Class<?> c = target.getClass();
        while (c != null) {
            try {
                Field f = c.getDeclaredField(name);
                f.setAccessible(true);
                return f.get(target);
            } catch (NoSuchFieldException e) {
                c = c.getSuperclass();
            } catch (Throwable t) {
                return null;
            }
        }
        return null;
    }
}
