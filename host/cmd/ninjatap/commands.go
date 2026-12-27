package main

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/MnemosyneLab/NinjaTap/host/internal/gesture"
	"github.com/MnemosyneLab/NinjaTap/host/internal/session"
)

type command struct {
	usage, summary string
}

func (c command) name() string {
	name, _, _ := strings.Cut(c.usage, " ")
	return name
}

var commands = []command{
	{"status", "Check pairing and screen geometry without capturing the screen."},
	{"screenshot [--ocr | --no-ocr] FILE.png", "Save a full-frame PNG. OCR is off by default."},
	{"tap X Y", "Tap near a button or card (up to 4 px of variation)."},
	{"tap_exact X Y", "Tap the exact pixel."},
	{"taps X Y [X Y ...]", "Tap 1–32 points in a single sequence."},
	{"long_press X Y MS", "Hold for about 1–10000 ms."},
	{"hold_drag X1 Y1 X2 Y2 [MS]", "Hold (default 500 ms), then drag. Start 140 px from both sides."},
	{"drag X1 Y1 X2 Y2", "Drag, settle at the endpoint, then lift."},
	{"slow_drag X1 Y1 X2 Y2", "Scroll slowly and lift in motion."},
	{"flick X1 Y1 X2 Y2", "Accelerate and lift quickly."},
	{"pinch CX CY START_GAP END_GAP", "Pinch or spread around a center. Gaps are in pixels."},
	{"back", "Send Android Back."},
	{"home", "Go to the Android home screen."},
	{"lock", "Lock the phone and turn off its display."},
	{"unlock", "Wake and unlock using the PIN configured on the phone."},
	{"read_clipboard", "Print the clipboard text without adding a newline."},
	{"write_clipboard TEXT | --stdin", "Replace clipboard text. Use --stdin for UTF-8 input or -- before literal flags."},
	{"pull REMOTE LOCAL", "Download from shared storage to an unused path."},
	{"push LOCAL REMOTE", "Upload to an unused path in Android shared storage."},
	{"guide", "Print the offline operating guide."},
	{"mcp", "Serve the tools and ninjatap://guide over stdio."},
}

func lookup(name string) (command, bool) {
	for _, c := range commands {
		if c.name() == name {
			return c, true
		}
	}
	return command{}, false
}

func help(w io.Writer) {
	fmt.Fprintln(w, `Usage: ninjatap [options] COMMAND [arguments]
Coordinates are pixels from the top left of the current full frame.

  --env-file PATH  Read pairing values from this file (or NINJATAP_ENV_FILE)
  --json           Emit a JSON result or a JSON error on stderr
  --rotation N     Require the screenshot rotation (0–3) for a gesture
  --view WxH       Use resized full-frame coordinates with --rotation
  --version        Print the host version
  -h, --help       Show help (also available after COMMAND)

Commands:`)
	for _, c := range commands {
		fmt.Fprintf(w, "  %-40s %s\n", c.usage, c.summary)
	}
	fmt.Fprintln(w, "\nPairing: NINJATAP_URL, NINJATAP_SECRET, NINJATAP_TLS_FINGERPRINT. See ninjatap guide.")
}

func wantsHelp(args []string) bool {
	for _, a := range args {
		if a == "--" {
			break
		}
		if a == "-h" || a == "--help" {
			return true
		}
	}
	return false
}

func parse(c command, args []string, in io.Reader) (session.Request, error) {
	r := session.Request{Name: c.name()}
	literal := len(args) > 0 && args[0] == "--"
	if literal {
		args = args[1:]
	}
	switch r.Name {
	case "screenshot":
		var path string
		var mode string
		for _, arg := range args {
			switch {
			case !literal && arg == "--":
				literal = true
			case !literal && (arg == "--ocr" || arg == "--no-ocr"):
				if mode != "" && mode != arg {
					return r, errors.New("--ocr and --no-ocr are mutually exclusive")
				}
				mode = arg
			case !literal && strings.HasPrefix(arg, "-"):
				return r, errors.New("unknown screenshot option")
			case arg == "" || path != "":
				return r, errors.New("expected one output path")
			default:
				path = arg
			}
		}
		if !strings.EqualFold(filepath.Ext(path), ".png") {
			return r, errors.New("expected a .png output path")
		}
		r.OCR = mode == "--ocr"
		var err error
		r.Path, err = filepath.Abs(path)
		return r, err
	case "write_clipboard":
		if len(args) != 1 {
			return r, errors.New("provide TEXT or --stdin")
		}
		switch {
		case !literal && args[0] == "--stdin":
			data, err := io.ReadAll(io.LimitReader(in, (256<<10)+1))
			if err != nil {
				return r, err
			}
			if len(data) > 256<<10 {
				return r, errors.New("clipboard input exceeds 256 KiB")
			}
			r.Text = string(data)
		case !literal && strings.HasPrefix(args[0], "-"):
			return r, errors.New("use -- before text starting with -")
		default:
			r.Text = args[0]
		}
		if !utf8.ValidString(r.Text) {
			return r, errors.New("clipboard input must be UTF-8")
		}
	case "push", "pull":
		if len(args) != 2 {
			return r, errors.New("expected two file paths")
		}
		r.LocalPath, r.RemotePath = args[0], args[1]
		if r.Name == "pull" {
			r.LocalPath, r.RemotePath = r.RemotePath, r.LocalPath
		}
	case "tap", "tap_exact", "taps", "long_press", "hold_drag", "drag", "slow_drag", "flick", "pinch":
		var err error
		r.Gesture, err = parseGesture(r.Name, args)
		return r, err
	default:
		if len(args) > 0 {
			return r, errors.New("unexpected arguments")
		}
	}
	return r, nil
}

func parseGesture(name string, args []string) (gesture.Request, error) {
	var g gesture.Request
	count := len(args)
	switch name {
	case "tap", "tap_exact":
		if count != 2 {
			return g, errors.New("expected one x y pair")
		}
	case "taps":
		if count < 2 || count%2 != 0 || count > 2*gesture.MaxTaps {
			return g, fmt.Errorf("expected 1–%d x y pairs", gesture.MaxTaps)
		}
	case "long_press":
		if count != 3 {
			return g, errors.New("expected x y ms")
		}
	case "hold_drag":
		if count != 4 && count != 5 {
			return g, errors.New("expected two x y pairs and optional ms")
		}
	default:
		if count != 4 {
			return g, errors.New("expected four integers")
		}
	}
	nums := make([]int, count)
	for i, v := range args {
		n, err := strconv.Atoi(v)
		if err != nil {
			return g, fmt.Errorf("argument %d must be an integer", i+1)
		}
		nums[i] = n
	}
	if name == "pinch" {
		g.StartGap, g.EndGap = nums[2], nums[3]
		nums = nums[:2]
	}
	if count%2 == 1 {
		g.MS = nums[count-1]
		nums = nums[:count-1]
	} else if name == "hold_drag" {
		g.MS = gesture.HoldDragMS
	}
	for i := 0; i < len(nums); i += 2 {
		g.Points = append(g.Points, gesture.Point{X: nums[i], Y: nums[i+1]})
	}
	return g, nil
}
