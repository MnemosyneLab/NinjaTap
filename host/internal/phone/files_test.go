package phone

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestTransfers(t *testing.T) {
	const remote = "/sdcard/Download/测试 #1 & 2+3%.bin"
	for _, data := range [][]byte{nil, bytes.Repeat([]byte{0x00, 0xff}, maxRequest)} {
		t.Run(fmt.Sprint(len(data)), func(t *testing.T) {
			length := strconv.Itoa(len(data))
			c := paired(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/files" || r.URL.Query().Get("path") != remote {
					t.Errorf("unexpected path %s", r.URL)
				}
				switch r.Method {
				case "PUT":
					if r.Header.Get("Content-Type") != "application/octet-stream" || r.Header.Get("Content-Length") != length {
						t.Error("missing file headers")
					}
					body, err := io.ReadAll(r.Body)
					if err != nil || !bytes.Equal(body, data) {
						t.Errorf("upload body mismatch (error: %v)", err)
					}
					w.WriteHeader(201)
					io.WriteString(w, `{"status":"ok"}`)
				case "GET":
					w.Header().Set("Content-Length", length)
					w.Write(data)
				default:
					t.Errorf("method %s", r.Method)
				}
			})
			dir := t.TempDir()
			source, dest := filepath.Join(dir, "source"), filepath.Join(dir, "dest")
			if err := os.WriteFile(source, data, 0600); err != nil {
				t.Fatal(err)
			}
			if n, err := c.Push(t.Context(), source, remote); err != nil || n != int64(len(data)) {
				t.Fatalf("push %d bytes: %v", n, err)
			}
			if n, err := c.Pull(t.Context(), remote, dest); err != nil || n != int64(len(data)) {
				t.Fatalf("pull %d bytes: %v", n, err)
			}
			got, err := os.ReadFile(dest)
			if err != nil || !bytes.Equal(got, data) {
				t.Fatalf("download body mismatch (error: %v)", err)
			}
		})
	}
}

func TestPullNeverPublishesInvalidData(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "new")
	c := paired(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("path") {
		case "truncated":
			w.Header().Set("Content-Length", "100")
			io.WriteString(w, "short")
		case "unbounded":
			w.(http.Flusher).Flush()
			io.WriteString(w, "chunked")
		case "missing":
			http.Error(w, "file or parent directory not found", 404)
		case "race":
			if err := os.WriteFile(dest, []byte("original"), 0600); err != nil {
				t.Error(err)
			}
			io.WriteString(w, "replacement")
		}
	})
	for _, file := range []string{"truncated", "unbounded", "missing"} {
		if _, err := c.Pull(t.Context(), file, dest); err == nil {
			t.Errorf("unexpected success: %s", file)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Fatalf("partial files after %s: %v (%v)", file, entries, err)
		}
	}
	if _, err := c.Pull(t.Context(), "race", dest); err == nil {
		t.Error("overwrote existing destination")
	}
	if b, err := os.ReadFile(dest); err != nil || string(b) != "original" {
		t.Fatalf("destination not preserved: %q (%v)", b, err)
	}
}

func TestChecksLocalFileBeforeTransfer(t *testing.T) {
	dir := t.TempDir()
	c := paired(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request") })
	if _, err := c.Push(t.Context(), dir, "remote"); err == nil {
		t.Error("accepted directory")
	}
	if _, err := c.Pull(t.Context(), "remote", dir); err == nil {
		t.Error("accepted existing destination")
	}
	link := filepath.Join(dir, "dangling")
	if err := os.Symlink("missing", link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := c.Pull(t.Context(), "remote", link); err == nil {
		t.Error("accepted dangling symlink")
	}
}

func TestPushRejectsConflict(t *testing.T) {
	src := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(src, nil, 0600); err != nil {
		t.Fatal(err)
	}
	c := paired(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "destination file already exists", 409) })
	if _, err := c.Push(t.Context(), src, "remote"); err == nil || err.Error() != "destination file already exists" {
		t.Fatalf("expected remote conflict, got %v", err)
	}
}
