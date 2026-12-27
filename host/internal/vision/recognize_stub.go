//go:build !darwin || !cgo

package vision

import (
	"context"
	"errors"
)

func Recognize(ctx context.Context, png []byte) ([]Element, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, errors.New("OCR requires macOS and a NinjaTap build with cgo enabled")
}
