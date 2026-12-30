// Package session implements the operations shared by the CLI and MCP server.
package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/MnemosyneLab/NinjaTap/host/internal/gesture"
	"github.com/MnemosyneLab/NinjaTap/host/internal/phone"
	"github.com/MnemosyneLab/NinjaTap/host/internal/vision"
)

const Version = "1.1.0"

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
	reference reference
	phone     Device
	recognize func(context.Context, []byte) ([]vision.Element, error)
	acting    sync.Mutex
	// Only a successful screenshot changes the coordinate frame. The player
	// rejects a stale rotation before writing the first contact.
	frame atomic.Pointer[Display]
}

func New(device Device) *Session {
	return &Session{phone: device, recognize: vision.Recognize}
}

type Request struct {
	MeasureScroll, NewOnly bool
	Reference              []byte `json:"-"`
	GuardFrame             string
	TargetRegion           *vision.Region
	TargetText             string
	Remember               bool
	Name                   string
	Gesture                gesture.Request
	Rotation               *int
	Path                   string
	OCR                    bool
	Region                 *vision.Region
	Width                  int
	OCROnly                bool
	NoSave                 bool
	Wait, ExpectText       string
	TimeoutMS              int
	Text                   string
	LocalPath, RemotePath  string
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
	Scroll  *vision.ScrollResult `json:"scroll,omitempty"`
	FrameID string               `json:"frame_id,omitempty"`
	After   *Observation         `json:"after,omitempty"`
	Text    string               `json:"text"`
	PNG     []byte               `json:"-"`
	Preview *vision.Preview      `json:"preview,omitempty"`
	*Display
	InputTiming  *InputTiming     `json:"input_timing,omitempty"`
	ScreenOn     *bool            `json:"screen_on,omitempty"`
	ScreenBridge *bool            `json:"screen_bridge,omitempty"`
	Path         string           `json:"path,omitempty"`
	Elements     []vision.Element `json:"elements,omitempty"`
	Warning      string           `json:"warning,omitempty"`
	Bytes        *int64           `json:"bytes,omitempty"`
}

func (s *Session) Call(ctx context.Context, r Request) (Result, error) {
	var err error
	switch r.Name {
	case "plan_riyue", "type_riyue":
		return s.input(ctx, r)
	case "status":
		type statusDetailer interface {
			StatusDetail(context.Context) (phone.StatusDetail, error)
		}
		var detail phone.StatusDetail
		if d, ok := s.phone.(statusDetailer); ok {
			detail, err = d.StatusDetail(ctx)
			if err != nil {
				return Result{}, err
			}
		} else {
			rotation, err := s.phone.Status(ctx)
			if errors.Is(err, phone.ErrScreenOff) {
				detail = phone.StatusDetail{ScreenOn: false}
			} else if err != nil {
				return Result{}, err
			} else {
				detail = phone.StatusDetail{Rotation: rotation, ScreenOn: true}
			}
		}
		suffix := ""
		if detail.ScreenBridge != nil && !*detail.ScreenBridge {
			suffix = " screen_bridge=unavailable"
		}
		if !detail.ScreenOn {
			return Result{Text: "ok screen_off" + suffix, ScreenOn: new(bool), ScreenBridge: detail.ScreenBridge}, nil
		}
		d := display(detail.Rotation)
		on := true
		return Result{
			Display:      d,
			ScreenOn:     &on,
			ScreenBridge: detail.ScreenBridge,
			Text:         fmt.Sprintf("ok %dx%d rotation=%d%s", d.Width, d.Height, d.Rotation, suffix),
		}, nil
	case "screenshot":
		return s.screenshot(ctx, r)
	case "lock", "unlock":
		if !s.acting.TryLock() {
			return Result{}, errors.New("device busy")
		}
		defer s.acting.Unlock()
		s.reference = reference{}
		err = s.phone.SetLocked(ctx, r.Name == "lock")
	case "read_clipboard":
		text, err := s.phone.ReadClipboard(ctx)
		return Result{Text: text}, err
	case "write_clipboard":
		err = s.phone.WriteClipboard(ctx, r.Text)
	case "push", "pull":
		return s.transfer(ctx, r)
	default:
		return s.action(ctx, r)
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
	} else if len(r.Gesture.Points) > 0 {
		if frame := s.frame.Load(); frame != nil {
			rotation = frame.Rotation
		} else {
			var err error
			rotation, err = s.phone.Display(ctx)
			if err != nil {
				return err
			}
		}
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

func validateOutput(r Request) error {
	if (r.NoSave || r.OCROnly) && r.Path != "" {
		return errors.New("in-memory output cannot have a file path")
	}
	if r.OCROnly && (r.Width != 0 || r.NoSave) {
		return errors.New("ocr_only cannot be combined with PNG output options")
	}
	if r.Path != "" && (!filepath.IsAbs(r.Path) || !strings.EqualFold(filepath.Ext(r.Path), ".png")) {
		return errors.New("path must be an absolute .png path")
	}
	return nil
}

func (s *Session) screenshot(ctx context.Context, r Request) (Result, error) {
	if err := validateOutput(r); err != nil {
		return Result{}, err
	}
	// Keep observation and input ordered even while OCR is running.
	if !s.acting.TryLock() {
		return Result{}, errors.New("device busy")
	}
	defer s.acting.Unlock()
	png, rotation, err := s.phone.Capture(ctx)
	if err != nil {
		return Result{}, err
	}
	return s.output(ctx, r, snapshot{raw: png, rotation: rotation})
}

// Process the original frame in memory. Only the requested view may be saved.
func (s *Session) output(ctx context.Context, r Request, frame snapshot) (Result, error) {
	result := Result{Display: display(frame.rotation), Path: r.Path, PNG: frame.raw}
	area, err := r.Region.Bounds(result.Width, result.Height)
	if err != nil {
		return Result{}, err
	}
	if !r.OCROnly && (r.Region != nil || r.Width != 0) {
		layout, err := vision.Layout(r.Region, r.Width, result.Width, result.Height)
		if err != nil {
			return Result{}, err
		}
		src := frame.img
		if src == nil {
			src, err = png.Decode(bytes.NewReader(frame.raw))
			if err != nil {
				return Result{}, err
			}
		}
		result.Preview = layout
		result.PNG, err = layout.Render(src)
		if err != nil {
			return Result{}, err
		}
	}
	if r.OCROnly {
		result.PNG = nil
	}
	if r.Path != "" {
		if err := savePNG(r.Path, result.PNG); err != nil {
			return Result{}, err
		}
	}
	if r.OCR || r.OCROnly {
		elements := frame.labels
		if !frame.recognized {
			elements, err = s.recognize(ctx, frame.raw)
		}
		if err != nil {
			result.Warning = "Text recognition failed: " + err.Error()
			result.Text = result.Warning
		} else {
			if r.Region != nil {
				elements = vision.InRegion(elements, area)
			}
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
	s.remember(r, &result, frame.raw)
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
