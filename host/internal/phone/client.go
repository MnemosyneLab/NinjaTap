// Package phone talks to the paired NinjaTap player over HTTPS.
package phone

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/MnemosyneLab/NinjaTap/host/internal/gesture"
)

const (
	maxRequest = 256 << 10 // phone/src/http.rs MAX_BODY_BYTES
	maxJSON    = 8 << 20
	maxPNG     = 32 << 20
)

type Client struct {
	origin    string
	secret    string
	transport *http.Transport
}

func New(baseURL, secret, fingerprint string) (*Client, error) {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		(u.EscapedPath() != "" && u.EscapedPath() != "/") || strings.ContainsAny(baseURL, "?#") ||
		strings.HasSuffix(u.Host, ":") {
		return nil, errors.New("NINJATAP_URL must be the phone HTTPS origin, for example https://192.0.2.10:8787")
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return nil, errors.New("invalid NINJATAP_URL port")
		}
	}
	if secret == "" || strings.TrimSpace(secret) != secret || strings.ContainsFunc(secret, func(r rune) bool { return r < ' ' || r > '~' }) {
		return nil, errors.New("invalid NINJATAP_SECRET")
	}
	pin, err := hex.DecodeString(strings.ReplaceAll(strings.TrimSpace(fingerprint), ":", ""))
	if err != nil || len(pin) != sha256.Size {
		return nil, errors.New("NINJATAP_TLS_FINGERPRINT must be the phone's full SHA-256 fingerprint (64 hex digits)")
	}

	tr := &http.Transport{
		DisableCompression:  true,
		DialContext:         dial,
		TLSHandshakeTimeout: 10 * time.Second,
		IdleConnTimeout:     30 * time.Second,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			// The self-signed leaf is the trust anchor. Verify the pin during
			// the handshake, before sending any HTTP headers or request body.
			InsecureSkipVerify: true,
			VerifyConnection: func(s tls.ConnectionState) error {
				if len(s.PeerCertificates) == 0 || sha256.Sum256(s.PeerCertificates[0].Raw) != [sha256.Size]byte(pin) {
					return errors.New("phone TLS verification failed: certificate fingerprint mismatch")
				}
				return nil
			},
		},
	}
	return &Client{origin: strings.TrimSuffix(u.String(), "/"), secret: secret, transport: tr}, nil
}

// File transfers may run for minutes. Bound each network stall, without
// imposing a wall-clock limit on an actively streaming file.
type idleConn struct{ net.Conn }

func dial(ctx context.Context, network, addr string) (net.Conn, error) {
	d := net.Dialer{Timeout: 10 * time.Second}
	conn, err := d.DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	return idleConn{conn}, nil
}

func (c idleConn) Read(p []byte) (int, error) {
	if err := c.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		return 0, err
	}
	return c.Conn.Read(p)
}

func (c idleConn) Write(p []byte) (int, error) {
	// HTTP may wait for response headers concurrently with uploading the
	// request body. Progress in either direction renews both deadlines.
	if err := c.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		return 0, err
	}
	return c.Conn.Write(p)
}

type result struct {
	Status       string `json:"status"`
	Detail       string `json:"detail"`
	Rotation     *int   `json:"rotation"`
	Width        *int   `json:"width"`
	Height       *int   `json:"height"`
	ScreenBridge *bool  `json:"screen_bridge"`
	Text         string `json:"text"`
}

// StatusDetail describes the /screen health check, including optional screen bridge reachability.
type StatusDetail struct {
	Rotation     int
	ScreenOn     bool
	ScreenBridge *bool
}

// ErrScreenOff signals a paired player with no active coordinate frame.
var ErrScreenOff = errors.New("screen_off")

func (r result) check() error {
	switch {
	case r.Status == "ok":
		return nil
	case r.Status == "screen_off":
		return ErrScreenOff
	case r.Detail != "":
		return errors.New(r.Detail)
	case r.Status != "":
		return errors.New(r.Status)
	default:
		return errors.New("missing phone response status")
	}
}

var errNotFound = errors.New("not found")

func (c *Client) send(ctx context.Context, method, path string, body io.Reader, size int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.origin+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.secret)
	if method == http.MethodPut {
		req.Header.Set("Content-Type", "application/octet-stream")
		req.ContentLength = size
		if size == 0 {
			req.Body = http.NoBody // send Content-Length: 0, not a chunked stream
		}
	} else {
		req.Header.Set("Content-Type", "application/json")
	}
	// A single round trip: never follow a redirect with the bearer token.
	resp, err := c.transport.RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("phone request failed: %w", err)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp, nil
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var r result
	if json.Unmarshal(b, &r) == nil && r.Status != "" && r.Status != "ok" {
		return nil, r.check()
	}
	msg := strings.TrimSpace(string(b))
	if resp.StatusCode == http.StatusNotFound && msg == "not found" {
		return nil, errNotFound
	}
	if msg == "" {
		msg = resp.Status
	}
	return nil, errors.New(msg)
}

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if int64(len(b)) > limit {
		return nil, errors.New("phone response too large")
	}
	return b, err
}

func readResult(r io.Reader) (result, error) {
	var reply result
	b, err := readLimited(r, maxJSON)
	if err != nil {
		return reply, err
	}
	if err := json.Unmarshal(b, &reply); err != nil {
		return result{}, fmt.Errorf("invalid phone response: %w", err)
	}
	return reply, reply.check()
}

func (c *Client) request(ctx context.Context, timeout time.Duration, method, path string, data any) (result, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var body bytes.Buffer
	if data != nil {
		enc := json.NewEncoder(&body)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(data); err != nil {
			return result{}, err
		}
		body.Truncate(body.Len() - 1) // exclude the encoder's trailing newline
		if body.Len() > maxRequest {
			return result{}, errors.New("request body exceeds 256 KiB")
		}
	}
	resp, err := c.send(ctx, method, path, &body, 0)
	if err != nil {
		return result{}, err
	}
	defer resp.Body.Close()
	return readResult(resp.Body)
}

func (c *Client) Display(ctx context.Context) (int, error) {
	rotation, err := c.Status(ctx)
	if errors.Is(err, errNotFound) {
		// Older players only supported upright portrait.
		return 0, nil
	}
	return rotation, err
}

// Status requires a real /screen response for connectivity diagnostics.
func (c *Client) Status(ctx context.Context) (int, error) {
	detail, err := c.StatusDetail(ctx)
	if err != nil {
		return 0, err
	}
	if !detail.ScreenOn {
		return 0, ErrScreenOff
	}
	return detail.Rotation, nil
}

// StatusDetail queries /screen and preserves optional diagnostics such as
// screen_bridge availability even when the display is off.
func (c *Client) StatusDetail(ctx context.Context) (StatusDetail, error) {
	r, err := c.request(ctx, 10*time.Second, "GET", "/screen", nil)
	if errors.Is(err, ErrScreenOff) {
		return StatusDetail{ScreenOn: false, ScreenBridge: r.ScreenBridge}, nil
	}
	if err != nil {
		return StatusDetail{}, err
	}
	if r.Rotation == nil || *r.Rotation < 0 || *r.Rotation > 3 {
		return StatusDetail{}, errors.New("invalid display rotation")
	}
	width, height := gesture.Size(*r.Rotation)
	if (r.Width != nil || r.Height != nil) && (r.Width == nil || r.Height == nil || *r.Width != width || *r.Height != height) {
		return StatusDetail{}, fmt.Errorf("invalid display size for rotation %d (expected %dx%d)", *r.Rotation, width, height)
	}
	return StatusDetail{Rotation: *r.Rotation, ScreenOn: true, ScreenBridge: r.ScreenBridge}, nil
}

func (c *Client) Capture(ctx context.Context) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	resp, err := c.send(ctx, "GET", "/screencap", nil, 0)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := readLimited(resp.Body, maxPNG)
	if err != nil {
		return nil, 0, err
	}
	// Readiness failures such as screen_off arrive as JSON with HTTP 200.
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil ||
		!bytes.HasSuffix(data, []byte("\x00\x00\x00\x00IEND\xaeB\x60\x82")) {
		var r result
		if json.Unmarshal(data, &r) == nil && r.Status != "" && r.Status != "ok" {
			return nil, 0, r.check()
		}
		return nil, 0, errors.New("screencap did not return a complete PNG")
	}
	rotation := 0
	if values := resp.Header.Values("X-NinjaTap-Rotation"); len(values) != 0 {
		if len(values) != 1 || len(values[0]) != 1 || values[0] < "0" || values[0] > "3" {
			return nil, 0, errors.New("invalid screenshot rotation")
		}
		rotation = int(values[0][0] - '0')
	}
	width, height := gesture.Size(rotation)
	if config.Width != width || config.Height != height {
		return nil, 0, fmt.Errorf("invalid screenshot size for rotation %d (expected %dx%d)", rotation, width, height)
	}
	return data, rotation, nil
}

func (c *Client) Inject(ctx context.Context, rotation int, steps []gesture.Step, waitMS int) error {
	timeout := 20*time.Second + time.Duration(waitMS)*time.Millisecond
	_, err := c.request(ctx, timeout, "POST", "/inject", map[string]any{"rotation": rotation, "sequence": steps})
	return err
}

func (c *Client) Key(ctx context.Context, key string) error {
	_, err := c.request(ctx, 20*time.Second, "POST", "/key", map[string]string{"key": key})
	return err
}

func (c *Client) SetLocked(ctx context.Context, locked bool) error {
	path, timeout := "/screen/unlock", 25*time.Second
	if locked {
		path, timeout = "/screen/lock", 20*time.Second
	}
	_, err := c.request(ctx, timeout, "POST", path, nil)
	return err
}

func (c *Client) ReadClipboard(ctx context.Context) (string, error) {
	r, err := c.request(ctx, 20*time.Second, "GET", "/clipboard", nil)
	if err != nil {
		return "", err
	}
	return r.Text, nil
}

func (c *Client) WriteClipboard(ctx context.Context, text string) error {
	if !utf8.ValidString(text) {
		return errors.New("clipboard text must be valid UTF-8")
	}
	_, err := c.request(ctx, 20*time.Second, "POST", "/clipboard", map[string]string{"text": text})
	return err
}
