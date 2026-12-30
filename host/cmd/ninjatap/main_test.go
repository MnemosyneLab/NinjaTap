package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MnemosyneLab/NinjaTap/host/internal/gesture"
	"github.com/MnemosyneLab/NinjaTap/host/internal/session"
)

func cli(t *testing.T, code int, stdin string, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	got := run(t.Context(), args, strings.NewReader(stdin), &stdout, &stderr)
	if got != code || code == 0 && stderr.Len() != 0 || code != 0 && stdout.Len() != 0 {
		t.Fatalf("%q: exit %d, want %d, output %q, error %q", args, got, code, stdout.String(), stderr.String())
	}
	if code != 0 {
		return stderr.String()
	}
	return stdout.String()
}

func TestOffline(t *testing.T) {
	t.Setenv("NINJATAP_ENV_FILE", filepath.Join(t.TempDir(), "absent"))
	if cli(t, 0, "", "guide") != guide {
		t.Fatal("guide drift")
	}
	cli(t, 0, "", "--help")
	cli(t, 0, "", "--version")
	for _, c := range commands {
		if !strings.Contains(cli(t, 0, "", c.name(), "--help"), c.usage) {
			t.Fatal(c)
		}
	}
	for _, line := range []string{"", "missing", "--bad", "--rotation 4 tap 1 1", "--rotation 0 status", "--view 300x650 tap 1 1", "--rotation 0 --view 632x1368 home",
		"status", "--json mcp", "tap 0", "tap 5 X", "taps", "taps 1 2 3", "hold_drag 1 2 3", "drag 1 2", "long_press 1 2",
		"back 1", "home --wait stable --width 320", "push a", "write_clipboard", "write_clipboard --stdin x", "write_clipboard --bad", "--env-file= status",
		"back --expect-text --ocr-only", "back --ocr-only --no-save", "back --ocr-only --width 16", "tap 1 2 --target-text --no-save", "screenshot --ocr --no-ocr a.png", "screenshot --bad a.png", "screenshot a.png b.png", "screenshot file.txt"} {
		cli(t, 2, "", strings.Fields(line)...)
	}
	if !json.Valid([]byte(cli(t, 2, "", "--json", "taps", "1"))) {
		t.Error("invalid JSON error")
	}
	cli(t, 2, "\xff", "write_clipboard", "--stdin")
	cli(t, 2, strings.Repeat("a", 1<<19), "write_clipboard", "--stdin")
}

func TestParse(t *testing.T) {
	for _, line := range []string{"tap 10 20", "tap_exact 10 20", "taps 10 20 30 40", "long_press 10 20 700", "hold_drag 200 500 250 600", "hold_drag 200 500 250 600 800", "drag 10 20 30 40", "flick 10 20 30 40", "slow_drag 10 20 30 40", "pinch 600 1200 200 400"} {
		fields := strings.Fields(line)
		c, _ := lookup(fields[0])
		r, err := parse(c, fields[1:], nil)
		if err != nil {
			t.Fatal(err)
		}
		g := r.Gesture
		g.Name = r.Name
		if _, _, err := gesture.Build(g, 0); err != nil {
			t.Fatal(line, err)
		}
		if r.Name == "hold_drag" && ((len(fields) == 5 && g.MS != 500) || (len(fields) == 6 && g.MS != 800)) {
			t.Fatal(line, g)
		}
	}
	c, _ := lookup("screenshot")
	for _, args := range [][]string{{"a.png"}, {"--ocr", "a.png"}, {"a.png", "--ocr"}, {"--no-ocr", "a.png"}} {
		r, err := parse(c, args, nil)
		if err != nil || r.OCR != strings.Contains(strings.Join(args, " "), "--ocr") || !filepath.IsAbs(r.Path) {
			t.Fatal(args, err)
		}
	}
	for _, name := range []string{"push", "pull"} {
		c, _ := lookup(name)
		paths := []string{"local", "remote"}
		if name == "pull" {
			paths = []string{"remote", "local"}
		}
		r, err := parse(c, paths, nil)
		if err != nil || r.LocalPath != "local" || r.RemotePath != "remote" {
			t.Fatal(r, err)
		}
	}
}

func TestPreview(t *testing.T) {
	for _, tc := range []struct {
		view     string
		rotation int
		p, want  gesture.Point
	}{
		{"632x1368", 2, gesture.Point{X: 250, Y: 480}, gesture.Point{X: 500, Y: 960}},
		{"650x300", 3, gesture.Point{X: 325, Y: 150}, gesture.Point{X: 1368, Y: 632}},
	} {
		g := gesture.Request{Points: []gesture.Point{tc.p}, StartGap: 50, EndGap: 100, MS: 400}
		if err := mapPreview(&g, tc.view, tc.rotation); err != nil || g.Points[0] != tc.want || g.MS != 400 || g.StartGap < 100 || g.EndGap < 200 {
			t.Fatal(g, err)
		}
	}
	for _, view := range []string{"", "632x0", "100x100", "1368x632", "632x1368", "x", "632x1368x"} {
		g := gesture.Request{Points: []gesture.Point{{X: 632, Y: 200}}}
		if err := mapPreview(&g, view, 0); err == nil {
			t.Fatal(view)
		}
	}
}

func TestScreenOffIsConnected(t *testing.T) {
	reply := `{"status":"screen_off"}`
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/screen" {
			t.Error("unexpected operation on dark screen")
		}
		io.WriteString(w, reply)
	}))
	defer server.Close()
	t.Setenv("NINJATAP_URL", server.URL)
	t.Setenv("NINJATAP_SECRET", "test")
	t.Setenv("NINJATAP_TLS_FINGERPRINT", fmt.Sprintf("%x", sha256.Sum256(server.Certificate().Raw)))
	t.Setenv("NINJATAP_ENV_FILE", os.DevNull)
	if got := cli(t, 0, "", "--json", "status"); strings.TrimSpace(got) != `{"text":"ok screen_off","screen_on":false}` {
		t.Error(got)
	}
	reply = `{"status":"screen_off","screen_bridge":false}`
	if got := cli(t, 0, "", "status"); strings.TrimSpace(got) != "ok screen_off screen_bridge=unavailable" {
		t.Error(got)
	}
	if got := cli(t, 0, "", "--json", "status"); strings.TrimSpace(got) != `{"text":"ok screen_off screen_bridge=unavailable","screen_on":false,"screen_bridge":false}` {
		t.Error(got)
	}
	reply = `{"status":"screen_off"}`
	cli(t, 1, "", "tap", "0", "0")
}

func TestCLIThroughTLS(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch r.Method + " " + r.URL.Path {
		case "GET /screen":
			io.WriteString(w, `{"status":"ok","rotation":0}`)
			return
		case "GET /clipboard":
			io.WriteString(w, `{"status":"ok","text":"一行\n第二行"}`)
			return
		case "POST /clipboard":
			if string(body) != `{"text":"汉字\n"}` && string(body) != `{"text":"--stdin"}` {
				t.Error(string(body))
			}
		case "POST /inject":
			var payload struct {
				Rotation int
				Sequence []gesture.Step
			}
			if err := json.Unmarshal(body, &payload); err != nil || len(payload.Sequence) == 0 {
				t.Error("invalid gesture", err)
			}
			if payload.Rotation == 0 {
				// Edge-navigation gestures (home/back) use the current /screen rotation.
				break
			}
			if payload.Rotation == 2 && len(payload.Sequence) > 10 {
				http.Error(w, `{"status":"rotation_changed"}`, 409)
				return
			}
			if payload.Rotation != 2 || payload.Sequence[0].X != 500 || payload.Sequence[0].Y != 960 {
				t.Error("invalid gesture", payload.Rotation, payload.Sequence[0])
			}
			http.Error(w, `{"status":"rotation_changed"}`, 409)
			return
		case "POST /key", "POST /screen/lock", "POST /screen/unlock":
		default:
			t.Error("unexpected request", r.URL)
		}
		io.WriteString(w, `{"status":"ok"}`)
	}))
	defer server.Close()
	t.Setenv("NINJATAP_URL", server.URL)
	t.Setenv("NINJATAP_SECRET", "test")
	t.Setenv("NINJATAP_TLS_FINGERPRINT", fmt.Sprintf("%x", sha256.Sum256(server.Certificate().Raw)))
	file := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINJATAP_ENV_FILE", file)
	if !strings.Contains(cli(t, 0, "", "--json", "status"), `"rotation":0`) {
		t.Fatal("missing zero rotation")
	}
	if cli(t, 0, "", "read_clipboard") != "一行\n第二行" {
		t.Fatal("clipboard changed")
	}
	cli(t, 0, "汉字\n", "write_clipboard", "--stdin")
	cli(t, 0, "", "write_clipboard", "--", "--stdin")
	for _, name := range []string{"home", "back", "unlock", "lock"} {
		if cli(t, 0, "", name) != "ok\n" {
			t.Fatal(name)
		}
	}
	for _, name := range []string{"home", "back"} {
		if cli(t, 0, "", "--rotation", "0", name) != "ok\n" {
			t.Fatal(name)
		}
		if res := cli(t, 1, "", "--json", "--rotation", "2", name); strings.TrimSpace(res) != `{"error":"rotation_changed"}` {
			t.Fatal(name, res)
		}
	}
	result := cli(t, 1, "", "--json", "--rotation", "2", "--view", "632x1368", "tap_exact", "250", "480")
	if strings.TrimSpace(result) != `{"error":"rotation_changed"}` {
		t.Error(result)
	}
}

func TestScreenshotOutputs(t *testing.T) {
	c, _ := lookup("screenshot")
	r, err := parse(c, strings.Fields("--no-save --region 0,10,80,120 --width 32"), nil)
	if err != nil || r.Path != "" || !r.NoSave || r.Width != 32 || r.Region.Y != 10 {
		t.Fatal(r, err)
	}
	for _, args := range []string{"--no-save x.png", "--ocr-only --no-ocr", "--no-save --region 1,-1,2,5", "--width 0 x.png", "--ocr-only --width 10"} {
		if _, err := parse(c, strings.Fields(args), nil); err == nil {
			t.Error(args)
		}
	}
	var buf bytes.Buffer
	for _, asJSON := range []bool{false, true} {
		buf.Reset()
		data := []byte{0, 1, 255}
		if err := writeResult(&buf, "screenshot", session.Result{PNG: data}, asJSON); err != nil {
			t.Fatal(err)
		}
		got := buf.Bytes()
		if asJSON {
			var result struct{ PNG []byte }
			if err := json.Unmarshal(got, &result); err != nil {
				t.Fatal(err)
			}
			got = result.PNG
		}
		if !bytes.Equal(data, got) {
			t.Fatal(got)
		}
	}
}

func TestRiyueCLI(t *testing.T) {
	dir := t.TempDir()
	before := filepath.Join(dir, "before.png")
	if err := os.WriteFile(before, []byte("ref"), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"type_riyue", before, filepath.Join(dir, "after.png"), "--stdin"}
	c, _ := lookup(args[0])
	r, err := parse(c, args[1:], strings.NewReader("甲 乙"))
	if err != nil || string(r.Reference) != "ref" || r.Path != args[2] || r.Text != "甲 乙" {
		t.Fatal(r, err)
	}
	for _, flags := range [][]string{nil, {"--rotation", "1"}} {
		if !strings.Contains(cli(t, 2, "甲", append(flags, args...)...), "--rotation 0") {
			t.Fatal(flags)
		}
	}
	t.Setenv("NINJATAP_RIYUE_ZIP", before)
	t.Setenv("NINJATAP_ENV_FILE", filepath.Join(dir, "absent"))
	if !strings.Contains(cli(t, 1, "", "plan_riyue", "甲"), "SHA-256") {
		t.Fatal("expected offline ZIP check")
	}
}
