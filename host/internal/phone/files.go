package phone

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
)

func filePath(remote string) string {
	return "/files?path=" + url.QueryEscape(remote)
}

func (c *Client) Pull(ctx context.Context, remote, local string) (int64, error) {
	if _, err := os.Lstat(local); err == nil {
		return 0, fmt.Errorf("destination already exists: %s", local)
	} else if !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	resp, err := c.send(ctx, "GET", filePath(remote), nil, 0)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.ContentLength < 0 {
		return 0, errors.New("missing download size")
	}
	pending, err := os.CreateTemp(filepath.Dir(local), ".ninjatap-download-*")
	if err != nil {
		return 0, err
	}
	defer os.Remove(pending.Name())
	size, err := io.Copy(pending, resp.Body)
	closeErr := pending.Close()
	if err != nil {
		return 0, fmt.Errorf("file download interrupted: %w", err)
	}
	if closeErr != nil {
		return 0, closeErr
	}
	if size != resp.ContentLength {
		return 0, errors.New("incomplete file download")
	}
	// Publish only a complete file. Link cannot replace a destination
	// (including a dangling symlink) created while we were downloading.
	if err := os.Link(pending.Name(), local); err != nil {
		return 0, err
	}
	return size, nil
}

func (c *Client) Push(ctx context.Context, local, remote string) (int64, error) {
	// Check before opening to avoid blocking on FIFOs, then use the actual
	// opened file for its size. A growing source cannot extend this upload.
	info, err := os.Stat(local)
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() {
		return 0, fmt.Errorf("not a local file: %s", local)
	}
	f, err := os.Open(local)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() {
		return 0, fmt.Errorf("not a local file: %s", local)
	}
	size := info.Size()
	resp, err := c.send(ctx, "PUT", filePath(remote), io.LimitReader(f, size), size)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if _, err := readResult(resp.Body); err != nil {
		return 0, err
	}
	return size, nil
}
