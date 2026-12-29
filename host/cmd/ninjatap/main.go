// Command ninjatap controls one paired phone or serves the same tools over MCP.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"

	"github.com/MnemosyneLab/NinjaTap/host/internal/config"
	"github.com/MnemosyneLab/NinjaTap/host/internal/mcpserver"
	"github.com/MnemosyneLab/NinjaTap/host/internal/phone"
	"github.com/MnemosyneLab/NinjaTap/host/internal/session"
)

//go:embed guide.md
var guide string

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, in io.Reader, out, stderr io.Writer) int {
	flags := flag.NewFlagSet("ninjatap", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	asJSON := flags.Bool("json", false, "")
	var envFile string
	flags.Func("env-file", "", func(value string) error {
		if value == "" {
			return errors.New("expected a file path")
		}
		envFile = value
		return nil
	})
	var rotation *int
	flags.Func("rotation", "", func(value string) error {
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 || n > 3 {
			return errors.New("expected a rotation from 0 to 3")
		}
		rotation = &n
		return nil
	})
	var view *string
	flags.Func("view", "", func(v string) error { view = &v; return nil })
	version := flags.Bool("version", false, "")
	fail := func(code int, err error) int {
		if *asJSON {
			json.NewEncoder(stderr).Encode(map[string]string{"error": err.Error()})
		} else {
			fmt.Fprintln(stderr, "ninjatap:", err)
		}
		return code
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			help(out)
			return 0
		}
		return fail(2, err)
	}
	args = flags.Args()
	if *version {
		fmt.Fprintln(out, session.Version)
		return 0
	}
	if len(args) == 0 {
		if *asJSON {
			return fail(2, errors.New("missing command"))
		}
		help(stderr)
		return 2
	}
	spec, found := lookup(args[0])
	if !found {
		return fail(2, fmt.Errorf("unknown command %q (see ninjatap --help)", args[0]))
	}
	if wantsHelp(args[1:]) {
		fmt.Fprintf(out, "Usage: ninjatap [options] %s\n%s\n", spec.usage, spec.summary)
		helpAction(out, spec.name())
		return 0
	}
	req, err := parse(spec, args[1:], in)
	if err != nil {
		return fail(2, fmt.Errorf("%w\nUsage: ninjatap [options] %s", err, spec.usage))
	}
	if req.Name == "type_riyue" {
		if rotation == nil || *rotation != 0 {
			return fail(2, errors.New("type_riyue requires --rotation 0"))
		}
	} else if rotation != nil && !isGesture(req.Name) {
		return fail(2, errors.New("--rotation requires a gesture"))
	}
	if (req.TargetRegion != nil || req.TargetText != "") && req.Reference == nil {
		return fail(2, errors.New("target options require --guard"))
	}
	if req.Reference != nil && rotation == nil {
		return fail(2, errors.New("--guard requires --rotation from the reference screenshot"))
	}
	req.Rotation = rotation
	if view != nil {
		if rotation == nil {
			return fail(2, errors.New("--view requires --rotation from the same screenshot"))
		}
		if len(req.Gesture.Points) == 0 {
			return fail(2, errors.New("--view requires a gesture with coordinates"))
		}
		if err := mapPreview(&req.Gesture, *view, *rotation); err != nil {
			return fail(2, err)
		}
	}
	if req.Name == "plan_riyue" {
		result, err := session.New(nil).Call(ctx, req)
		if err != nil {
			return fail(1, err)
		}
		if err = writeResult(out, req.Name, result, *asJSON); err != nil {
			return fail(1, err)
		}
		return 0
	}
	if req.Name == "guide" {
		if err := writeResult(out, req.Name, session.Result{Text: guide}, *asJSON); err != nil {
			return fail(1, err)
		}
		return 0
	}
	if req.Name == "mcp" && *asJSON {
		return fail(2, errors.New("mcp uses its own stdio protocol, omit --json"))
	}
	pair, err := config.Load(envFile)
	if err != nil {
		return fail(2, err)
	}
	device, err := phone.New(pair.URL, pair.Secret, pair.Fingerprint)
	if err != nil {
		return fail(2, err)
	}
	s := session.New(device)
	if req.Name == "mcp" {
		if err := mcpserver.Run(ctx, s.Call, guide); err != nil {
			return fail(1, err)
		}
		return 0
	}
	result, err := s.Call(ctx, req)
	if err != nil {
		return fail(1, err)
	}
	if !req.NoSave && req.Path == "" {
		result.PNG = nil
	}
	if err := writeResult(out, req.Name, result, *asJSON); err != nil {
		return fail(1, err)
	}
	// Keep the PNG stream clean without dropping OCR and scroll details.
	if !*asJSON && result.Path == "" && len(result.PNG) > 0 && result.Text != "" {
		fmt.Fprintln(stderr, result.Text)
	}
	if result.After != nil && result.After.State == "timeout" {
		return 3
	}
	return 0
}

func writeResult(out io.Writer, name string, result session.Result, asJSON bool) error {
	if result.Path == "" && len(result.PNG) > 0 {
		if asJSON {
			return json.NewEncoder(out).Encode(struct {
				session.Result
				PNGData []byte `json:"png"`
			}{result, result.PNG})
		}
		_, err := out.Write(result.PNG)
		return err
	}
	if asJSON {
		return json.NewEncoder(out).Encode(result)
	}
	if name == "read_clipboard" || name == "guide" {
		_, err := io.WriteString(out, result.Text)
		return err
	}
	_, err := fmt.Fprintln(out, result.Text)
	return err
}
