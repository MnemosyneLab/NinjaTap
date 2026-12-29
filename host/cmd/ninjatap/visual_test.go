package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MnemosyneLab/NinjaTap/host/internal/gesture"
	"github.com/MnemosyneLab/NinjaTap/host/internal/session"
)

// The screen changes only after the fake phone receives an actual injection.
func visualPhone(t *testing.T, before, after []byte) *atomic.Int32 {
	var injections atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /screencap":
			w.Header().Set("X-NinjaTap-Rotation", "0")
			if injections.Load() == 0 {
				w.Write(before)
			} else {
				w.Write(after)
			}
		case "POST /inject":
			injections.Add(1)
			io.WriteString(w, `{"status":"ok"}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv("NINJATAP_URL", server.URL)
	t.Setenv("NINJATAP_SECRET", "test")
	t.Setenv("NINJATAP_TLS_FINGERPRINT", fmt.Sprintf("%x", sha256.Sum256(server.Certificate().Raw)))
	t.Setenv("NINJATAP_ENV_FILE", os.DevNull)
	return &injections
}

func TestVisualCLIThroughTLS(t *testing.T) {
	frame := func(x int) []byte {
		img := image.NewGray(image.Rect(0, 0, gesture.Width, gesture.Height))
		draw.Draw(img, image.Rect(x-20, 480, x+20, 520), image.White, image.Point{}, draw.Src)
		var buf bytes.Buffer
		enc := png.Encoder{CompressionLevel: png.BestSpeed}
		if err := enc.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	before, after := frame(500), frame(570)
	tap := []string{"--json", "--rotation", "0", "tap_exact", "500", "500"}
	type output struct {
		session.Result
		Data []byte `json:"png"`
	}
	decode := func(t *testing.T, raw string) output {
		t.Helper()
		var got output
		if err := json.Unmarshal([]byte(raw), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	t.Run("preview and stable wait", func(t *testing.T) {
		count := visualPhone(t, before, after)
		preview := decode(t, cli(t, 0, "", "--json", "screenshot", "--no-save", "--region", "400,400,200,160", "--width", "100"))
		if preview.Preview == nil || preview.Preview.Region.X != 400 || preview.Path != "" {
			t.Fatal("preview metadata", preview.Preview)
		}
		img, err := png.Decode(bytes.NewReader(preview.Data))
		if err != nil || img.Bounds() != image.Rect(0, 0, 100, 80) {
			t.Fatal("invalid preview", err)
		}
		if r, _, _, _ := img.At(50, 50).RGBA(); r == 0 {
			t.Fatal("preview lost the icon at (500,500)")
		}
		got := decode(t, cli(t, 0, "", append(tap, "--wait", "stable", "--no-save")...))
		if got.After == nil || !got.After.Stable || !got.After.Changed || !bytes.Equal(got.Data, after) || count.Load() != 1 {
			t.Fatal("stable wait with --no-save", got.After, count.Load())
		}
	})
	t.Run("wait without screenshot or --no-save omits raw PNG", func(t *testing.T) {
		count := visualPhone(t, before, after)
		textOut := cli(t, 0, "", "home", "--wait", "stable")
		if strings.TrimSpace(textOut) != "action executed, wait ready" || count.Load() != 1 {
			t.Fatalf("unexpected plain output %q, injections %d", textOut, count.Load())
		}
		count2 := visualPhone(t, before, after)
		jsonOut := decode(t, cli(t, 0, "", "--json", "--rotation", "0", "home", "--wait", "stable"))
		if jsonOut.After == nil || !jsonOut.After.Stable || len(jsonOut.Data) != 0 || count2.Load() != 1 {
			t.Fatalf("expected JSON without png blob, got %+v pngLen=%d", jsonOut.After, len(jsonOut.Data))
		}
	})
	t.Run("guarded tap and stale replay", func(t *testing.T) {
		count := visualPhone(t, before, after)
		dir := t.TempDir()
		ref, path := filepath.Join(dir, "before.png"), filepath.Join(dir, "after.png")
		cli(t, 0, "", "screenshot", ref)
		args := append(tap, "--guard", ref, "--target-region", "400,400,200,200", "--wait", "changed", "--screenshot", path)
		got := decode(t, cli(t, 0, "", args...))
		if got.After == nil || got.After.State != "ready" || !got.After.Changed || got.Path != path || got.Data != nil {
			t.Fatal("changed wait", got.After, got.Path)
		}
		if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, after) {
			t.Fatal("wrong post-action PNG", err)
		}
		if msg := cli(t, 1, "", args...); !strings.Contains(msg, "stale_frame") || count.Load() != 1 {
			t.Fatal("stale guard", msg, count.Load())
		}
	})
	t.Run("separate PNG and progress with --no-save", func(t *testing.T) {
		count := visualPhone(t, before, after)
		var out, stderr bytes.Buffer
		status := run(t.Context(), append(tap[1:], "--wait", "changed", "--no-save"), nil, &out, &stderr)
		if status != 0 || !bytes.Equal(out.Bytes(), after) || !strings.Contains(stderr.String(), "wait ready") || count.Load() != 1 {
			t.Fatalf("exit %d, stderr %q, injections %d", status, stderr.String(), count.Load())
		}
	})
	t.Run("timeout never repeats tap", func(t *testing.T) {
		count := visualPhone(t, before, before)
		var out, stderr bytes.Buffer
		status := run(t.Context(), append(tap, "--wait", "changed", "--timeout", "500", "--no-save"), nil, &out, &stderr)
		if status != 3 || stderr.Len() != 0 || count.Load() != 1 {
			t.Fatalf("exit %d, stderr %q, injections %d", status, stderr.String(), count.Load())
		}
		got := decode(t, out.String())
		if got.After == nil || got.After.State != "timeout" || got.After.Changed || !bytes.Equal(got.Data, before) {
			t.Fatal("timeout should include last observation", got.After)
		}
	})
}
