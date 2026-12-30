// Package mcpserver exposes the same phone session as the CLI over stdio.
package mcpserver

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/MnemosyneLab/NinjaTap/host/internal/gesture"
	"github.com/MnemosyneLab/NinjaTap/host/internal/session"
	"github.com/MnemosyneLab/NinjaTap/host/internal/vision"
)

const guideURI = "ninjatap://guide"

const instructions = `Control one paired HONOR DNY-NX9. Start with status to check connectivity or screenshot to see the screen.
Inspect the PNG directly by default. Enable ocr=true only when text coordinates are useful.
Coordinates are pixels in the latest full frame, measured from the top left. For taps pass guard_frame from an uncropped screenshot to check the target before input. Stop and inspect a new frame on stale_frame.
Use wait="stable" on gestures, back or home to return a changed and settled PNG, or wait="changed" for the first change. Optionally add expect_text and timeout_ms. A timeout returns the last observation if available. Never automatically repeat input. On rotation_changed or a timeout, take a new screenshot before proceeding. A timed-out action may already have happened.
Prefer type_riyue for short Chinese text (one batch, up to 32 keys) on the configured keyboard. For long or mixed text prefer write_clipboard and paste. Verify the result before continuing.
Use lock and unlock only when requested. Leave verification, permissions and terms to the user.
Read the operating guide at ` + guideURI + "."

// Run serves a single stdio client until it disconnects or ctx is cancelled.
func Run(ctx context.Context, call func(context.Context, session.Request) (session.Result, error), guide string) error {
	return newServer(call, guide).Run(ctx, &mcp.StdioTransport{})
}

type tools struct {
	server *mcp.Server
	call   func(context.Context, session.Request) (session.Result, error)
}

func newServer(call func(context.Context, session.Request) (session.Result, error), guide string) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "ninjatap", Version: session.Version}, &mcp.ServerOptions{Instructions: instructions})
	s.AddResource(&mcp.Resource{URI: guideURI, Name: "operating_guide", Title: "NinjaTap operating guide", MIMEType: "text/markdown"},
		func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
				URI: guideURI, MIMEType: "text/markdown", Text: guide,
			}}}, nil
		})

	t := tools{s, call}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "screenshot",
		Description: "Return a PNG in memory. Optional region in full-frame pixels, width for a thumbnail, or ocr_only without an image. With ocr=true, also return full-frame text coordinates, boxes and confidence in structured content. Only complete boxes inside region are returned. Optionally save the same PNG to an absolute .png path. Legacy no_ocr inverts ocr. Supply at most one flag.",
	}, t.screenshot)

	for name, desc := range map[string]string{
		"status":         "Check the paired connection and current screen dimensions and rotation without capturing an image.",
		"lock":           "Lock the Android screen and turn off the display.",
		"unlock":         "Wake and unlock using the PIN configured on the phone.",
		"read_clipboard": "Read plain text from the phone clipboard. Empty text is a successful read.",
	} {
		add(t, name, desc, func(struct{}) session.Request { return session.Request{} })
	}

	for _, name := range []string{"back", "home"} {
		add(t, name, "Send Android "+name+".", func(actionArgs) session.Request { return session.Request{} })
	}
	tap := func(a tapArgs) session.Request {
		p := gesture.Point{X: a.X, Y: a.Y}
		r := session.Request{Gesture: gesture.Request{Points: []gesture.Point{p}}, TargetRegion: a.TargetRegion, TargetText: a.TargetText}
		if a.GuardFrame != nil {
			r.GuardFrame = *a.GuardFrame
		}
		return r
	}
	add(t, "tap", "Tap a button or card. The contact may land a few pixels away.", tap)
	add(t, "tap_exact", "Tap an exact pixel for small targets or coordinate tests.", tap)
	add(t, "taps", "Tap 1–32 points in order with short gaps in one gesture. Use only while the layout stays fixed.", func(a tapsArgs) session.Request {
		return session.Request{Gesture: gesture.Request{Points: a.Points}}
	})
	add(t, "long_press", "Press a point for about ms milliseconds (1–10000) and lift.", func(a pressArgs) session.Request {
		return session.Request{Gesture: gesture.Request{Points: []gesture.Point{{X: a.X, Y: a.Y}}, MS: a.MS}}
	})
	add(t, "hold_drag", "Hold the start for about ms milliseconds (default 500, range 1–10000), then drag without lifting. Start at least 140 px from either side. Useful for selecting text.", func(a holdArgs) session.Request {
		req := stroke(strokeArgs{lineArgs: a.lineArgs})
		req.Gesture.MS = gesture.HoldDragMS
		if a.MS != nil {
			req.Gesture.MS = *a.MS
		}
		return req
	})
	add(t, "drag", "Drag to the exact end point, settle, then lift.", stroke)
	add(t, "slow_drag", "Scroll slowly, lifting while still moving at the end point.", stroke)
	add(t, "flick", "Accelerate and lift quickly for paging or flinging.", stroke)
	add(t, "pinch", "Pinch or spread around (cx, cy). Gaps are finger distances in pixels. Keep both contacts on screen.", func(a pinchArgs) session.Request {
		return session.Request{Gesture: gesture.Request{Points: []gesture.Point{{X: a.CX, Y: a.CY}}, StartGap: a.StartGap, EndGap: a.EndGap}}
	})
	add(t, "plan_riyue", "Preview first-candidate keys without touching the phone.", func(a clipboardArgs) session.Request { return session.Request{Text: a.Text} })
	add(t, "type_riyue", "Short Chinese text in a focused, idle portrait Fcitx5 Rime (日) field. Use latest full frame_id. Inspect returned PNG for errors before continuing. Never retries or submits. For long or mixed text use write_clipboard and paste separately.", func(a struct {
		Text       string `json:"text"`
		GuardFrame string `json:"guard_frame"`
	}) session.Request {
		return session.Request{Text: a.Text, GuardFrame: a.GuardFrame, Remember: true}
	})
	add(t, "write_clipboard", "Replace the phone clipboard with text. Long-press the field and choose Paste separately.", func(a clipboardArgs) session.Request {
		return session.Request{Text: a.Text}
	})
	add(t, "pull", "Download an existing file under /sdcard to an unused local file path.", transfer)
	add(t, "push", "Upload a local file to an unused path under /sdcard in an existing directory.", transfer)
	return s
}

type screenshotArgs struct {
	Region  *vision.Region `json:"region,omitempty"`
	Width   int            `json:"width,omitempty"`
	OCROnly bool           `json:"ocr_only,omitempty"`
	Path    string         `json:"path,omitempty"`
	OCR     *bool          `json:"ocr,omitempty"`
	NoOCR   *bool          `json:"no_ocr,omitempty"`
}

func (t tools) screenshot(ctx context.Context, _ *mcp.CallToolRequest, a screenshotArgs) (*mcp.CallToolResult, any, error) {
	if a.OCR != nil && a.NoOCR != nil {
		return nil, nil, errors.New("ocr and no_ocr are mutually exclusive")
	}
	ocr := (a.OCR != nil && *a.OCR) || (a.NoOCR != nil && !*a.NoOCR)
	if a.OCROnly && (a.OCR != nil || a.NoOCR != nil) {
		return nil, nil, errors.New("use ocr_only alone")
	}
	res, err := t.call(ctx, session.Request{Name: "screenshot", Remember: true, Path: a.Path, OCR: ocr, Region: a.Region, Width: a.Width, OCROnly: a.OCROnly})
	if err != nil {
		return nil, nil, err
	}
	return frameResult(res), nil, nil
}

func frameResult(res session.Result) *mcp.CallToolResult {
	var content []mcp.Content
	if res.Text != "" {
		content = append(content, &mcp.TextContent{Text: res.Text})
	}
	if len(res.PNG) > 0 {
		content = append(content, &mcp.ImageContent{Data: res.PNG, MIMEType: "image/png"})
	}
	return &mcp.CallToolResult{Content: content, StructuredContent: res, IsError: res.After != nil && res.After.State == "timeout"}
}

// Typed inputs let the SDK validate required parameters before any phone action.
// Return raw text, including empty clipboard reads, without JSON string quoting.
func add[T any](t tools, name, description string, decode func(T) session.Request) {
	tool := &mcp.Tool{Name: name, Description: description}
	if name == "status" || name == "read_clipboard" || name == "plan_riyue" {
		tool.Annotations = &mcp.ToolAnnotations{ReadOnlyHint: true}
	}
	mcp.AddTool(t.server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, args T) (*mcp.CallToolResult, any, error) {
		if a, ok := any(args).(tapArgs); ok && a.GuardFrame != nil && *a.GuardFrame == "" {
			return nil, nil, errors.New("empty guard_frame")
		}
		req := decode(args)
		if a, ok := any(args).(interface{ observe(*session.Request) }); ok {
			a.observe(&req)
			req.Remember = true
		}
		req.Name = name

		res, err := t.call(ctx, req)
		if err != nil {
			return nil, nil, err
		}
		if res.After != nil || name == "type_riyue" {
			return frameResult(res), nil, nil
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: res.Text}}}, nil, nil
	})
}

type actionArgs struct {
	Wait       string         `json:"wait,omitempty" jsonschema:"changed or stable (wait for change then stability)"`
	TimeoutMS  int            `json:"timeout_ms,omitempty" jsonschema:"Observation deadline in milliseconds (default 3000)"`
	ExpectText string         `json:"expect_text,omitempty" jsonschema:"Also require this OCR substring"`
	Screenshot string         `json:"screenshot,omitempty" jsonschema:"Optional absolute path for the resulting PNG"`
	Region     *vision.Region `json:"region,omitempty" jsonschema:"Full-frame pixel area to watch and return"`
	Width      int            `json:"width,omitempty"`
	OCR        bool           `json:"ocr,omitempty"`
	OCROnly    bool           `json:"ocr_only,omitempty"`
}

func (a actionArgs) observe(r *session.Request) {
	r.Wait, r.TimeoutMS, r.ExpectText = a.Wait, a.TimeoutMS, a.ExpectText
	r.Path, r.Region, r.Width, r.OCR, r.OCROnly = a.Screenshot, a.Region, a.Width, a.OCR, a.OCROnly
}

type tapArgs struct {
	GuardFrame   *string        `json:"guard_frame,omitempty" jsonschema:"Latest uncropped frame_id. Require an unchanged target before tapping."`
	TargetRegion *vision.Region `json:"target_region,omitempty" jsonschema:"Original screen area containing the tap to validate against guard_frame"`
	TargetText   string         `json:"target_text,omitempty" jsonschema:"Exact OCR label required once inside the guarded region"`
	actionArgs
	gesture.Point
}

type tapsArgs struct {
	actionArgs
	Points []gesture.Point `json:"points"`
}

type pressArgs struct {
	actionArgs
	X  int `json:"x"`
	Y  int `json:"y"`
	MS int `json:"ms"`
}

type strokeArgs struct {
	Scroll  bool `json:"scroll,omitempty" jsonschema:"Estimate vertical content delta and overlap on drag, slow_drag or flick"`
	NewOnly bool `json:"new_only,omitempty" jsonschema:"Crop reliable motion to newly visible rows with 64px context"`
	lineArgs
}
type lineArgs struct {
	actionArgs
	X1 int `json:"x1"`
	Y1 int `json:"y1"`
	X2 int `json:"x2"`
	Y2 int `json:"y2"`
}

func stroke(a strokeArgs) session.Request {
	return session.Request{MeasureScroll: a.Scroll, NewOnly: a.NewOnly, Gesture: gesture.Request{Points: []gesture.Point{{X: a.X1, Y: a.Y1}, {X: a.X2, Y: a.Y2}}}}
}

type holdArgs struct {
	lineArgs
	MS *int `json:"ms,omitempty"`
}

type pinchArgs struct {
	actionArgs
	CX       int `json:"cx"`
	CY       int `json:"cy"`
	StartGap int `json:"start_gap"`
	EndGap   int `json:"end_gap"`
}

type clipboardArgs struct {
	Text string `json:"text"`
}

type transferArgs struct {
	Local  string `json:"local_path"`
	Remote string `json:"remote_path"`
}

func transfer(a transferArgs) session.Request {
	return session.Request{LocalPath: a.Local, RemotePath: a.Remote}
}
