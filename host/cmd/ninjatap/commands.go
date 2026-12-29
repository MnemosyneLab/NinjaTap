package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/MnemosyneLab/NinjaTap/host/internal/gesture"
	"github.com/MnemosyneLab/NinjaTap/host/internal/session"
	"github.com/MnemosyneLab/NinjaTap/host/internal/vision"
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
	{"screenshot [--ocr] [--region X,Y,W,H] [--width W] (FILE.png | --no-save | --ocr-only)", "PNG to file or memory (--no-save: stdout, base64 png in JSON)."},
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
	{"plan_riyue TEXT | --stdin", "Preview first-candidate keys offline using the local Riyue ZIP."},
	{"type_riyue BEFORE.png AFTER.png TEXT | --stdin", "Use --rotation 0 and a focused idle Fcitx5 Rime (日) frame. Check AFTER.png before continuing."},
	{"write_clipboard TEXT | --stdin", "Replace clipboard text. Use --stdin for UTF-8 input or -- before literal flags."},
	{"pull REMOTE LOCAL", "Download from shared storage to an unused path."},
	{"push LOCAL REMOTE", "Upload to an unused path in Android shared storage."},
	{"guide", "Print the offline operating guide."},
	{"mcp", "Serve the tools and ninjatap://guide over stdio."},
}

func isGesture(name string) bool {
	switch name {
	case "tap", "tap_exact", "taps", "long_press", "hold_drag", "drag", "slow_drag", "flick", "pinch", "home", "back":
		return true
	default:
		return false
	}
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
	fmt.Fprint(w, `Usage: ninjatap [options] COMMAND [arguments]
Coordinates are pixels from the top left of the current full frame.

  --env-file PATH  Read pairing values from this file (or NINJATAP_ENV_FILE)
  --json           Emit a JSON result or a JSON error on stderr
  --rotation N     Require the screenshot rotation (0–3) for a gesture
  --view WxH       Use resized full-frame coordinates with --rotation
  --version        Print the host version
  -h, --help       Show help (also available after COMMAND)

`)
	helpAction(w, "")
	fmt.Fprintln(w, "\nCommands:")
	for _, c := range commands {
		fmt.Fprintf(w, "  %-40s %s\n", c.usage, c.summary)
	}
	fmt.Fprintln(w, "\nPairing: NINJATAP_URL, NINJATAP_SECRET, NINJATAP_TLS_FINGERPRINT. See ninjatap guide.")
}

func helpAction(w io.Writer, name string) {
	switch name {
	case "", "tap", "tap_exact":
		fmt.Fprintln(w, `For tap and tap_exact: --guard FULL.png [--target-region X,Y,W,H] [--target-text TEXT]
  Use --rotation from that full screenshot. A stale target prevents the tap.`)
	case "drag", "slow_drag", "flick", "taps", "long_press", "hold_drag", "pinch", "home", "back":
	default:
		return
	}
	if name == "" || name == "drag" || name == "slow_drag" || name == "flick" {
		fmt.Fprintln(w, "For vertical drag, slow_drag or flick: --scroll [--new-only] to measure overlap.")
	}
	fmt.Fprintln(w, `After gestures, home or back, append --wait changed|stable [--timeout MS]
  [--expect-text TEXT] [--screenshot FILE.png | --no-save] [--region X,Y,W,H]
  [--width W] [--ocr | --ocr-only]. Default with output options: stable, 3000 ms.
  Use --no-save to emit PNG on stdout (base64 png in JSON). Timeout: exit 3.`)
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
		return parseImage(r, args, literal)
	case "type_riyue":
		if len(args) != 3 {
			return r, errors.New("provide BEFORE.png AFTER.png and TEXT or --stdin")
		}
		var err error
		r.Reference, err = readGuard(args[0])
		if err != nil {
			return r, err
		}
		r.Path, err = filepath.Abs(args[1])
		if err != nil {
			return r, err
		}
		args = args[2:]
		fallthrough
	case "plan_riyue", "write_clipboard":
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
				return r, errors.New("text input exceeds 256 KiB")
			}
			r.Text = string(data)
		case !literal && strings.HasPrefix(args[0], "-"):
			return r, errors.New("use -- before text starting with -")
		default:
			r.Text = args[0]
		}
		if !utf8.ValidString(r.Text) {
			return r, errors.New("text input must be UTF-8")
		}
	case "push", "pull":
		if len(args) != 2 {
			return r, errors.New("expected two file paths")
		}
		r.LocalPath, r.RemotePath = args[0], args[1]
		if r.Name == "pull" {
			r.LocalPath, r.RemotePath = r.RemotePath, r.LocalPath
		}
	case "tap", "tap_exact", "taps", "long_press", "hold_drag", "drag", "slow_drag", "flick", "pinch", "home", "back":
		var err error
		for i, arg := range args {
			if !literal && strings.HasPrefix(arg, "--") {
				r, err = parseImage(r, args[i:], false)
				if err != nil {
					return r, err
				}
				args = args[:i]
				break
			}
		}
		if r.Name == "home" || r.Name == "back" {
			if len(args) > 0 {
				return r, errors.New("unexpected arguments")
			}
			return r, nil
		}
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

func parseRegion(v string) (*vision.Region, error) {
	fields := strings.Split(v, ",")
	if len(fields) != 4 {
		return nil, errors.New("expected region X,Y,W,H")
	}
	var a [4]int
	for i, v := range fields {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || (i >= 2 && n == 0) {
			return nil, errors.New("invalid region X,Y,W,H")
		}
		a[i] = n
	}
	return &vision.Region{X: a[0], Y: a[1], Width: a[2], Height: a[3]}, nil
}

func parseImage(r session.Request, args []string, literal bool) (session.Request, error) {
	var path string
	var noOCR bool
	action := r.Name != "screenshot"
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		if literal || !strings.HasPrefix(arg, "-") {
			if action || path != "" || arg == "" {
				return r, errors.New("expected one output path")
			}
			path = arg
			continue
		}
		switch arg {
		case "--":
			literal = true
		case "--no-save":
			r.NoSave = true
		case "--ocr":
			r.OCR = true
		case "--no-ocr":
			noOCR = true
		case "--ocr-only":
			r.OCROnly = true
		case "--scroll", "--new-only":
			if r.Name != "drag" && r.Name != "slow_drag" && r.Name != "flick" {
				return r, errors.New("scroll measurement requires a stroke")
			}
			r.MeasureScroll = true
			if arg == "--new-only" {
				r.NewOnly = true
			}
		case "--guard", "--target-region", "--target-text":
			if (r.Name != "tap" && r.Name != "tap_exact") || len(args) == 0 || strings.TrimSpace(args[0]) == "" || strings.HasPrefix(args[0], "--") {
				return r, fmt.Errorf("invalid %s option", arg)
			}
			v := args[0]
			args = args[1:]
			switch arg {
			case "--guard":
				var err error
				r.Reference, err = readGuard(v)
				if err != nil {
					return r, err
				}
			case "--target-region":
				var err error
				r.TargetRegion, err = parseRegion(v)
				if err != nil {
					return r, err
				}
			case "--target-text":
				r.TargetText = v
			}
		case "--wait", "--timeout", "--expect-text", "--screenshot":
			if !action || len(args) == 0 || strings.TrimSpace(args[0]) == "" || strings.HasPrefix(args[0], "--") {
				return r, fmt.Errorf("unexpected or incomplete option %s", arg)
			}
			v := args[0]
			args = args[1:]
			switch arg {
			case "--wait":
				if v != "changed" && v != "stable" {
					return r, errors.New("wait must be changed or stable")
				}
				r.Wait = v
			case "--timeout":
				n, err := strconv.Atoi(v)
				if err != nil || n < 1 || n > 60000 {
					return r, errors.New("timeout must be 1–60000 ms")
				}
				r.TimeoutMS = n
			case "--expect-text":
				r.ExpectText = v
			case "--screenshot":
				path = v
			}
		case "--region", "--width":
			if len(args) == 0 {
				return r, fmt.Errorf("missing value for %s", arg)
			}
			var err error
			if arg == "--region" {
				r.Region, err = parseRegion(args[0])
				if err != nil {
					return r, err
				}
			} else {
				r.Width, err = strconv.Atoi(args[0])
				if err != nil || r.Width <= 0 {
					return r, errors.New("expected a positive preview width")
				}
			}
			args = args[1:]
		default:
			return r, fmt.Errorf("unknown screenshot option %q", arg)
		}
	}
	if noOCR && (r.OCR || r.OCROnly) {
		return r, errors.New("conflicting OCR options")
	}
	if r.NoSave || r.OCROnly || (action && path == "") {
		if path != "" || r.OCROnly && (r.NoSave || r.Width != 0) {
			return r, errors.New("conflicting screenshot outputs")
		}
		if action && r.Width != 0 && !r.NoSave {
			return r, errors.New("--width requires --screenshot or --no-save")
		}
		return r, nil
	}
	if !strings.EqualFold(filepath.Ext(path), ".png") {
		return r, errors.New("expected a .png output path or in-memory output")
	}
	var err error
	r.Path, err = filepath.Abs(path)
	return r, err
}

func readGuard(v string) ([]byte, error) {
	f, err := os.Open(v)
	if err != nil {
		return nil, err
	}
	const maxPNG = 32 << 20
	raw, err := io.ReadAll(io.LimitReader(f, maxPNG+1))
	f.Close()
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || len(raw) > maxPNG {
		return nil, errors.New("invalid reference PNG size")
	}
	return raw, nil
}
