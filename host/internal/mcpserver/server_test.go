package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/MnemosyneLab/NinjaTap/host/internal/gesture"
	"github.com/MnemosyneLab/NinjaTap/host/internal/session"
)

// Run a second copy of this test binary as the stdio server. The fixture echoes
// decoded actions, so the test exercises both the wire schema and the mapping.
func TestStdio(t *testing.T) {
	const guide = "# NinjaTap Agent 操作指南\n"
	if os.Getenv("NINJATAP_TEST_STDIO") == "1" {
		if err := Run(t.Context(), fixture, guide); err != nil {
			t.Fatal(err)
		}
		os.Exit(0) // Keep go test's PASS line off the MCP stream.
	}

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStdio$")
	cmd.Env = append(os.Environ(), "NINJATAP_TEST_STDIO=1")
	cmd.Stderr = os.Stderr
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	list, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	want := "back drag flick hold_drag home lock long_press pinch plan_riyue pull push read_clipboard screenshot slow_drag status tap tap_exact taps type_riyue unlock write_clipboard"
	if strings.Join(names, " ") != want {
		t.Errorf("tools: %v", names)
	}
	resource, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "ninjatap://guide"})
	if err != nil || len(resource.Contents) != 1 || resource.Contents[0].MIMEType != "text/markdown" || resource.Contents[0].Text != guide {
		t.Fatalf("guide: %+v, %v", resource, err)
	}

	call := func(name, args string) *mcp.CallToolResult {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: json.RawMessage(args)})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return res
	}

	points := []gesture.Point{{X: 200, Y: 0}, {X: 800, Y: 900}}
	const stroke = `{"x1":200,"y1":0,"x2":800,"y2":900}`
	for _, test := range []struct {
		name, args string
		want       session.Request
	}{
		{"status", "{}", session.Request{}},
		{"tap", `{"x":200,"y":0,"guard_frame":"latest","target_text":"label"}`, session.Request{Gesture: gesture.Request{Points: points[:1]}, GuardFrame: "latest", TargetText: "label"}},
		{"home", `{"wait":"changed","timeout_ms":2500}`, session.Request{Wait: "changed", TimeoutMS: 2500}},
		{"tap", `{"x":200,"y":0,"wait":"stable","expect_text":"标题","width":320}`, session.Request{Gesture: gesture.Request{Points: points[:1]}, Wait: "stable", ExpectText: "标题", Width: 320}},
		{"tap_exact", `{"x":200,"y":0}`, session.Request{Gesture: gesture.Request{Points: points[:1]}}},
		{"taps", `{"points":[{"x":200,"y":0},{"x":800,"y":900}]}`, session.Request{Gesture: gesture.Request{Points: points}}},
		{"long_press", `{"x":200,"y":0,"ms":700}`, session.Request{Gesture: gesture.Request{Points: points[:1], MS: 700}}},
		{"drag", stroke, session.Request{Gesture: gesture.Request{Points: points}}},
		{"drag", `{"x1":200,"y1":0,"x2":800,"y2":900,"scroll":true,"new_only":true}`, session.Request{MeasureScroll: true, NewOnly: true, Gesture: gesture.Request{Points: points}}},
		{"hold_drag", stroke, session.Request{Gesture: gesture.Request{Points: points, MS: 500}}},
		{"hold_drag", `{"x1":200,"y1":0,"x2":800,"y2":900,"ms":900}`, session.Request{Gesture: gesture.Request{Points: points, MS: 900}}},
		{"pinch", `{"cx":200,"cy":0,"start_gap":50,"end_gap":80}`, session.Request{Gesture: gesture.Request{Points: points[:1], StartGap: 50, EndGap: 80}}},
		{"plan_riyue", `{"text":"测试"}`, session.Request{Text: "测试"}},
		{"type_riyue", `{"text":"测试","guard_frame":"latest"}`, session.Request{Text: "测试", GuardFrame: "latest", Remember: true}},
		{"write_clipboard", `{"text":"测试\n "}`, session.Request{Text: "测试\n "}},
		{"push", `{"local_path":"a","remote_path":"b"}`, session.Request{LocalPath: "a", RemotePath: "b"}},
	} {
		test.want.Name = test.name
		if len(test.want.Gesture.Points) > 0 || test.name == "home" {
			test.want.Remember = true
		}
		result := call(test.name, test.args)
		var got session.Request
		text := result.Content[0].(*mcp.TextContent).Text
		if result.IsError || json.Unmarshal([]byte(text), &got) != nil || !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s %s: got %s, want %+v", test.name, test.args, text, test.want)
		}
	}

	for args, want := range map[string]string{
		"{}": "", `{"ocr":false}`: "", `{"no_ocr":true}`: "",
		`{"ocr":true}`: "OCR warning", `{"no_ocr":false}`: "OCR warning",
		`{"path":"/tmp/frame.png"}`: "/tmp/frame.png",
	} {
		res := call("screenshot", args)
		fields, ok := res.StructuredContent.(map[string]any)
		if !ok || fields["frame_id"] != "latest" || fields["png"] != nil {
			t.Fatalf("missing reference or duplicated image in structured result: %v", fields)
		}
		blocks := res.Content
		if want != "" {
			if len(blocks) != 2 || blocks[0].(*mcp.TextContent).Text != want {
				t.Fatalf("screenshot %s: %+v", args, res)
			}
			blocks = blocks[1:]
		}
		if res.IsError || len(blocks) != 1 {
			t.Fatalf("screenshot %s: %+v", args, res)
		}
		img := blocks[0].(*mcp.ImageContent)
		if img.MIMEType != "image/png" || string(img.Data) != "\x89PNG" {
			t.Errorf("screenshot image: %+v", img)
		}
	}
	if res := call("screenshot", `{"ocr_only":true,"region":{"x":20,"y":35,"width":80,"height":70}}`); res.IsError || len(res.Content) != 1 || res.Content[0].(*mcp.TextContent).Text != "label" {
		t.Fatalf("regional text only: %+v", res)
	}
	res := call("back", `{"wait":"stable"}`)
	fields, _ := res.StructuredContent.(map[string]any)
	after, _ := fields["after"].(map[string]any)
	if !res.IsError || after["state"] != "timeout" || len(res.Content) != 2 || string(res.Content[1].(*mcp.ImageContent).Data) != "last" {
		t.Fatalf("timed out action must retain its last frame and state: %+v", res)
	}

	if result := call("read_clipboard", "{}"); result.IsError || result.Content[0].(*mcp.TextContent).Text != "" {
		t.Errorf("empty clipboard: %+v", result)
	}
	if result := call("screenshot", `{"path":"relative.png"}`); !result.IsError || len(result.Content) != 1 || result.Content[0].(*mcp.TextContent).Text != "absolute path required" {
		t.Errorf("screenshot error: %+v", result)
	}
	for name, args := range map[string]string{
		"screenshot": `{"ocr":true,"no_ocr":false}`,
		"tap_exact":  `{"x":5,"y":5,"guard_frame":""}`, "tap": `{"x":5}`, "taps": `{"points":[{"y":5}]}`,
		"home": `{"typo":true}`, "unlock": "{}",
	} {
		res := call(name, args)
		if !res.IsError || (name == "unlock" && res.Content[0].(*mcp.TextContent).Text != "unauthorized") {
			t.Errorf("%s %s: %+v", name, args, res)
		}
	}
}

func fixture(_ context.Context, req session.Request) (session.Result, error) {
	switch req.Name {
	case "screenshot":
		if req.OCROnly && req.Region != nil && req.Region.X == 20 && req.Region.Y == 35 && req.Region.Width == 80 && req.Region.Height == 70 {
			return session.Result{Text: "label"}, nil
		}
		if req.Path == "relative.png" {
			return session.Result{}, errors.New("absolute path required")
		}
		res := session.Result{Text: req.Path, PNG: []byte("\x89PNG")}
		if req.Remember {
			res.FrameID = "latest"
		}
		if req.OCR {
			res.Text = "OCR warning"
		}
		return res, nil
	case "back":
		return session.Result{Text: "timeout", PNG: []byte("last"), After: &session.Observation{State: "timeout"}}, nil
	case "read_clipboard":
		return session.Result{}, nil
	case "unlock":
		return session.Result{}, errors.New("unauthorized")
	}
	data, err := json.Marshal(req)
	return session.Result{Text: string(data)}, err
}
