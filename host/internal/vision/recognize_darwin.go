//go:build darwin && cgo

package vision

/*
#cgo LDFLAGS: -framework Foundation -framework Vision
#include <stdlib.h>
#include <stdint.h>

void *newTextRequest(void);
void cancelTextRequest(void *request);
void releaseTextRequest(void *request);
char *runTextRequest(void *request, const void *data, size_t size, uintptr_t handle);
*/
import "C"

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"runtime/cgo"
	"unsafe"
)

type frame struct {
	width, height int
	hits          []hit
}

//export ninjatapTextHit
func ninjatapTextHit(handle C.uintptr_t, text *C.char, n C.int, x, y, w, h, confidence C.double) {
	f := cgo.Handle(handle).Value().(*frame)
	box := pixelBox(f.width, f.height, float64(x), float64(y), float64(w), float64(h))
	f.hits = append(f.hits, hit{box: box, text: C.GoStringN(text, n), confidence: float64(confidence)})
}

// Recognize runs Vision in memory, without saving a copy of the frame to disk.
func Recognize(ctx context.Context, data []byte) ([]Element, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	f := frame{width: cfg.Width, height: cfg.Height}
	handle := cgo.NewHandle(&f)
	defer handle.Delete()
	request := C.newTextRequest()
	defer C.releaseTextRequest(request)

	cancelled := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		C.cancelTextRequest(request)
		close(cancelled)
	})
	msg := C.runTextRequest(request, unsafe.Pointer(&data[0]), C.size_t(len(data)), C.uintptr_t(handle))
	if !stop() {
		<-cancelled // The cancellation callback must finish before releasing the request.
	}
	if msg != nil {
		defer C.free(unsafe.Pointer(msg))
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if msg != nil {
		return nil, errors.New(C.GoString(msg))
	}
	return elements(f.hits), nil
}
