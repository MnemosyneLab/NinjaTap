// Package session implements the operations shared by the CLI and MCP server.
package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/MnemosyneLab/NinjaTap/host/internal/gesture"
	"github.com/MnemosyneLab/NinjaTap/host/internal/phone"
	"github.com/MnemosyneLab/NinjaTap/host/internal/vision"
)

const Version = "1.0.0"

type Device interface {
	Status(context.Context) (int, error)
	Display(context.Context) (int, error)
	Capture(context.Context) ([]byte, int, error)
	Inject(context.Context, int, []gesture.Step, int) error
	Key(context.Context, string) error
	SetLocked(context.Context, bool) error
	ReadClipboard(context.Context) (string, error)
	WriteClipboard(context.Context, string) error
	Pull(context.Context, string, string) (int64, error)
	Push(context.Context, string, string) (int64, error)
}

type Session struct {
	phone     Device
	recognize func(context.Context, []byte) ([]vision.Element, error)
	capturing sync.Mutex
	// Only a successful screenshot changes the coordinate frame. The player
	// rejects a stale rotation before writing the first contact.
	frame atomic.Pointer[Display]
}

func New(device Device) *Session {
	return &Session{phone: device, recognize: vision.Recognize}
}

type Request struct {
	Name                  string
	Gesture               gesture.Request
	Rotation              *int
	Path                  string
	OCR                   bool
	Text                  string
	LocalPath, RemotePath string
}

type Display struct {
	Rotation int `json:"rotation"`
	Width    int `json:"width"`
	Height   int `json:"height"`
}

func display(rotation int) *Display {
	w, h := gesture.Size(rotation)
	return &Display{rotation, w, h}
}

type Result struct {
	Text string `json:"text"`
	PNG  []byte `json:"-"`
	*Display
	ScreenOn *bool            `json:"screen_on,omitempty"`
	Path     string           `json:"path,omitempty"`
	Elements []vision.Element `json:"elements,omitempty"`
	Warning  string           `json:"warning,omitempty"`
	Bytes    *int64           `json:"bytes,omitempty"`
}

func (s *Session) Call(ctx context.Context, r Request) (Result, error) {
	var err error
	switch r.Name {
	case "status":
		rotation, err := s.phone.Status(ctx)
		if errors.Is(err, phone.ErrScreenOff) {
			return Result{Text: "ok screen_off", ScreenOn: new(bool)}, nil
		}
		if err != nil {
			return Result{}, err
		}
		d := display(rotation)
		on := true
		return Result{Display: d, ScreenOn: &on, Text: fmt.Sprintf("ok %dx%d rotation=%d", d.Width, d.Height, d.Rotation)}, nil
	case "screenshot":
		return s.screenshot(ctx, r)
	case "home", "back":
		err = s.phone.Key(ctx, r.Name)
	case "lock", "unlock":
		err = s.phone.SetLocked(ctx, r.Name == "lock")
	case "read_clipboard":
		text, err := s.phone.ReadClipboard(ctx)
		return Result{Text: text}, err
	case "write_clipboard":
		err = s.phone.WriteClipboard(ctx, r.Text)
	case "push", "pull":
		return s.transfer(ctx, r)
	default:
		err = s.play(ctx, r)
	}
	if err != nil {
		return Result{}, err
	}
	return Result{Text: "ok"}, nil
}

func (s *Session) play(ctx context.Context, r Request) error {
	var rotation int
	if r.Rotation != nil {
		rotation = *r.Rotation
	} else if frame := s.frame.Load(); frame != nil {
		rotation = frame.Rotation
	} else {
		var err error
		rotation, err = s.phone.Display(ctx)
		if err != nil {
			return err
		}
	}
	r.Gesture.Name = r.Name
	steps, wait, err := gesture.Build(r.Gesture, rotation)
	if err != nil {
		return err
	}
	return s.phone.Inject(ctx, rotation, steps, wait)
}

func (s *Session) screenshot(ctx context.Context, r Request) (Result, error) {
	if r.Path != "" && (!filepath.IsAbs(r.Path) || !strings.EqualFold(filepath.Ext(r.Path), ".png")) {
		return Result{}, errors.New("path must be an absolute .png path")
	}
	// Don't let an older, slower OCR call publish after a newer frame.
	if !s.capturing.TryLock() {
		return Result{}, errors.New("device busy")
	}
	defer s.capturing.Unlock()
	png, rotation, err := s.phone.Capture(ctx)
	if err != nil {
		return Result{}, err
	}
	result := Result{PNG: png, Display: display(rotation), Path: r.Path}
	if r.Path != "" {
		if err := savePNG(r.Path, png); err != nil {
			return Result{}, err
		}
	}
	if r.OCR {
		elements, err := s.recognize(ctx, png)
		if err != nil {
			result.Warning = "Text recognition failed: " + err.Error()
			result.Text = result.Warning
		} else {
			result.Elements = elements
			result.Text = vision.Format(elements)
		}
	}
	if r.Path != "" {
		if result.Text != "" {
			result.Text += "\n"
		}
		result.Text += "Saved " + r.Path
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	s.frame.Store(result.Display)
	return result, nil
}

// Replace an old screenshot atomically without following a destination symlink.
func savePNG(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".ninjatap-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func (s *Session) transfer(ctx context.Context, r Request) (Result, error) {
	local := r.LocalPath
	if local == "" || r.RemotePath == "" {
		return Result{}, errors.New("both file paths are required")
	}
	if strings.HasPrefix(local, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return Result{}, err
		}
		local = home + local[1:]
	}
	// Leave upload paths intact so the OS resolves ".." after symlinks.
	var n int64
	var err error
	verb, dest := "Downloaded", local
	if r.Name == "pull" {
		dir, file := filepath.Split(local)
		if dir == "" {
			dir = "."
		}
		dir, err = filepath.EvalSymlinks(dir)
		if err != nil {
			return Result{}, err
		}
		local, err = filepath.Abs(filepath.Join(dir, file))
		if err != nil {
			return Result{}, err
		}
		dest = local
		n, err = s.phone.Pull(ctx, r.RemotePath, local)
	} else {
		verb, dest = "Uploaded", r.RemotePath
		n, err = s.phone.Push(ctx, local, r.RemotePath)
	}
	if err != nil {
		return Result{}, err
	}
	return Result{Text: fmt.Sprintf("%s %d bytes to %s", verb, n, dest), Path: dest, Bytes: &n}, nil
}
