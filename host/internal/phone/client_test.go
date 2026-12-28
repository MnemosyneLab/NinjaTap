package phone

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MnemosyneLab/NinjaTap/host/internal/gesture"
)

func paired(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fake-secret" {
			t.Error("missing or incorrect authentication")
		}
		handler(w, r)
	}))
	t.Cleanup(s.Close)
	sum := sha256.Sum256(s.Certificate().Raw)
	c, err := New(s.URL+"/", "fake-secret", strings.ReplaceAll(fmt.Sprintf("% X", sum), " ", ":"))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestNewRejectsInvalidPairing(t *testing.T) {
	pin := strings.Repeat("af", 32)
	for _, u := range []string{"http://fixture", "https://", "https://a:b@fixture", "https://fixture/a",
		"https://fixture?x", "https://fixture#x", "https://fixture:65536", "https://fixture:0"} {
		if _, err := New(u, "secret", pin); err == nil {
			t.Errorf("accepted %s", u)
		}
	}
	for _, fingerprint := range []string{"", "ab", strings.Repeat("zz", 32)} {
		if _, err := New("https://fixture", "secret", fingerprint); err == nil {
			t.Error("accepted invalid fingerprint")
		}
	}
	for _, secret := range []string{"", "foo\r\nbar", " leading"} {
		if _, err := New("https://fixture", secret, pin); err == nil {
			t.Error("accepted invalid secret")
		}
	}
}

func TestMismatchStopsBeforeHTTP(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("received HTTP request with an unpaired certificate")
	}))
	defer s.Close()
	c, err := New(s.URL, "secret", strings.Repeat("af", 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Status(t.Context()); err == nil || !strings.Contains(err.Error(), "fingerprint mismatch") {
		t.Fatalf("got %v", err)
	}
}

func TestNoRedirectOrReplay(t *testing.T) {
	c := paired(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/key" {
			t.Error("followed redirect")
		}
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	})
	if err := c.Key(t.Context(), "home"); err == nil {
		t.Fatal("accepted redirect")
	}
}

func TestPlayerRoutes(t *testing.T) {
	ctx := t.Context()
	for _, test := range []struct {
		route, body string
		call        func(*Client) error
	}{
		{"POST /key", `{"key":"home"}`, func(c *Client) error { return c.Key(ctx, "home") }},
		{"POST /key", `{"key":"back"}`, func(c *Client) error { return c.Key(ctx, "back") }},
		{"POST /screen/lock", "", func(c *Client) error { return c.SetLocked(ctx, true) }},
		{"POST /screen/unlock", "", func(c *Client) error { return c.SetLocked(ctx, false) }},
		{"POST /inject", `{"rotation":2,"sequence":[{"action":"sleep","ms":100}]}`, func(c *Client) error {
			return c.Inject(ctx, 2, []gesture.Step{{Action: "sleep", MS: 100}}, 100)
		}},
		{"POST /clipboard", `{"text":"中文&\n"}`, func(c *Client) error { return c.WriteClipboard(ctx, "中文&\n") }},
		{"GET /clipboard", "", func(c *Client) error {
			s, err := c.ReadClipboard(ctx)
			if s != "中文&\n" {
				t.Errorf("clipboard %q", s)
			}
			return err
		}},
	} {
		t.Run(test.route, func(t *testing.T) {
			c := paired(t, func(w http.ResponseWriter, r *http.Request) {
				b, err := io.ReadAll(r.Body)
				if err != nil || r.Method+" "+r.URL.Path != test.route || string(b) != test.body {
					t.Errorf("got %s %s %q (%v)", r.Method, r.URL, b, err)
				}
				io.WriteString(w, `{"status":"ok","text":"中文&\n"}`)
			})
			if err := test.call(c); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestStatus(t *testing.T) {
	for _, test := range []struct {
		code     int
		body     string
		rotation int
		fail     string
	}{
		{200, `{"status":"ok","width":2736,"height":1264,"rotation":3}`, 3, ""},
		{200, `{"status":"ok","rotation":2}`, 2, ""},
		{200, `{"status":"ok","width":2736,"height":1264,"rotation":0}`, 0, "invalid display size"},
		{200, `{"status":"ok","rotation":4}`, 0, "invalid display rotation"},
		{200, `{"status":"ok","rotation":true}`, 0, "invalid phone response"},
		{200, `{"status":"ok"}`, 0, "invalid display rotation"},
		{200, `{"status":"screen_off"}`, 0, "screen_off"},
		{401, `{"status":"unauthorized"}`, 0, "unauthorized"},
		{503, "device busy\n", 0, "device busy"},
		{404, "not found\n", 0, "not found"},
	} {
		c := paired(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.Path != "/screen" {
				t.Error(r.Method, r.URL)
			}
			w.WriteHeader(test.code)
			io.WriteString(w, test.body)
		})
		rot, err := c.Status(t.Context())
		if rot != test.rotation || (err == nil) != (test.fail == "") || err != nil && !strings.Contains(err.Error(), test.fail) {
			t.Errorf("%s: rotation=%d err=%v", test.body, rot, err)
		}
		if test.code == 404 {
			if rot, err := c.Display(t.Context()); rot != 0 || err != nil {
				t.Fatalf("legacy display: rotation=%d err=%v", rot, err)
			}
		}
	}
}

func TestCapture(t *testing.T) {
	frame := func(w, h int) []byte {
		var b bytes.Buffer
		if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	portrait, landscape := frame(1264, 2736), frame(2736, 1264)
	for _, test := range []struct {
		header   string
		body     []byte
		rotation int
		fail     string
	}{
		{"", portrait, 0, ""},
		{"1", landscape, 1, ""},
		{"2", portrait, 2, ""},
		{"3", landscape, 3, ""},
		{"4", portrait, 0, "invalid screenshot rotation"},
		{"0", landscape, 0, "invalid screenshot size"},
		{"0", portrait[:len(portrait)-4], 0, "PNG"},
		{"", []byte(`{"status":"screen_off"}`), 0, "screen_off"},
	} {
		c := paired(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.Path != "/screencap" {
				t.Error(r.Method, r.URL)
			}
			if test.header != "" {
				w.Header().Set("X-NinjaTap-Rotation", test.header)
			}
			w.Write(test.body)
		})
		b, rot, err := c.Capture(t.Context())
		if test.fail != "" {
			if err == nil || !strings.Contains(err.Error(), test.fail) {
				t.Errorf("expected %s, got %v", test.fail, err)
			}
		} else if err != nil || !bytes.Equal(b, test.body) || rot != test.rotation {
			t.Errorf("header=%q: rotation=%d err=%v", test.header, rot, err)
		}
	}
}

func TestPlayerFailure(t *testing.T) {
	c := paired(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/clipboard":
			io.WriteString(w, `{"status":"unavailable","detail":"helper failed"}`)
		case "/inject":
			w.WriteHeader(409)
			io.WriteString(w, `{"status":"rotation_changed"}`)
		case "/screen/unlock":
			w.WriteHeader(409)
			io.WriteString(w, `{"status":"screen_pin_reset_required"}`)
		default:
			t.Errorf("unexpected route %s", r.URL)
		}
	})
	ctx := t.Context()
	if _, err := c.ReadClipboard(ctx); err == nil || err.Error() != "helper failed" {
		t.Errorf("clipboard: %v", err)
	}
	if err := c.Inject(ctx, 3, []gesture.Step{}, 0); err == nil || err.Error() != "rotation_changed" {
		t.Errorf("inject: %v", err)
	}
	if err := c.SetLocked(ctx, false); err == nil || err.Error() != "screen_pin_reset_required" {
		t.Errorf("unlock: %v", err)
	}
}

func TestScreenBridgeFailureIsReportedWithoutReplay(t *testing.T) {
	for _, status := range []string{"screen_bridge_ready_timeout", "screen_bridge_result_timeout", "screen_control_timeout"} {
		t.Run(status, func(t *testing.T) {
			var calls atomic.Int32
			c := paired(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(http.StatusGatewayTimeout)
				fmt.Fprintf(w, `{"status":%q}`, status)
			})
			if err := c.SetLocked(t.Context(), false); err == nil || err.Error() != status || calls.Load() != 1 {
				t.Fatalf("calls=%d err=%v", calls.Load(), err)
			}
		})
	}
}

func TestBeforeSend(t *testing.T) {
	c := paired(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request") })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := c.Key(ctx, "home"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, s := range []string{"\xff", strings.Repeat("x", maxRequest), strings.Repeat("\n", maxRequest/2)} {
		if err := c.WriteClipboard(t.Context(), s); err == nil {
			t.Fatal("accepted invalid text")
		}
	}
}
