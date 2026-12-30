package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"runtime"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/embedded"
	"github.com/egoist/mygo"
)

//go:embed icon.png
var icon []byte

const frontend = "mygo://localhost"

func webOrigin() string {
	if runtime.GOOS == "windows" {
		return "http://mygo.localhost"
	}
	return frontend
}

func start(ctx context.Context, fs *flag.FlagSet, args []string) (*HostService, error) {
	demo := fs.Bool("demo", false, "Run an isolated local demo")
	dataDir := fs.String("data-dir", "", "engine data directory")
	harnesses := fs.String("harnesses", "", "optional JSON harness profiles file")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() != 0 {
		return nil, errors.New("unexpected positional argument")
	}
	var pathErr error
	fs.Visit(func(f *flag.Flag) {
		if f.Name != "data-dir" && f.Name != "harnesses" {
			return
		}
		if *demo {
			pathErr = fmt.Errorf("--demo cannot be combined with --%s", f.Name)
		} else if v := strings.TrimSpace(f.Value.String()); v == "" || strings.HasPrefix(v, "-") {
			pathErr = fmt.Errorf("--%s requires a path", f.Name)
		}
	})
	if pathErr != nil {
		return nil, pathErr
	}

	origins := []string{webOrigin()}
	h := &HostService{caller: callerURL, pick: pickDirectory, open: mygo.Shell.OpenExternal, demo: *demo}
	if *demo {
		d, err := embedded.StartDemo(ctx, embedded.DemoOptions{AllowedOrigins: origins})
		if err != nil {
			return nil, err
		}
		h.engine, h.workID = d.Instance, d.WorkID
		return h, nil
	}

	// The engine treats a missing profile file as optional. An explicit path must exist.
	if *harnesses != "" {
		if info, err := os.Stat(*harnesses); err != nil || !info.Mode().IsRegular() {
			return nil, errors.New("--harnesses must point to an existing JSON file")
		}
	}
	if *dataDir != "" {
		if info, err := os.Stat(strings.TrimSpace(*dataDir)); err == nil && !info.IsDir() {
			return nil, errors.New("--data-dir must be a directory")
		}
	}
	inst, err := embedded.Start(ctx, embedded.Options{
		DataDir: *dataDir, HarnessConfig: *harnesses, AllowedOrigins: origins,
	})
	if err != nil {
		if *harnesses == "" {
			return nil, err
		}
		// Profile errors can include user-provided IDs, keys and values.
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			return nil, fmt.Errorf("invalid --harnesses JSON at byte %d", syntax.Offset)
		}
		return nil, errors.New("cannot start engine: check --harnesses JSON profiles and ensure --data-dir is writable and not in use")
	}
	h.engine = inst
	return h, nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() (err error) {
	h, err := start(context.Background(), flag.CommandLine, os.Args[1:])
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, h.engine.Shutdown(nil)) }()
	mygo.App.SetName("AgentHub")
	mygo.SetFrontend(embedded.UIFS())
	mygo.BindAs("HostService", h)
	mygo.App.WhenReady(func() {
		w := mygo.NewWindow(mygo.WindowOptions{
			Title: "AgentHub", URL: frontend + "/", Width: 1360, Height: 880, MinWidth: 800, MinHeight: 580,
			Frameless: true, BackgroundColor: "#1a1a20", StateKey: "main",
		})
		w.Page().OnWillNavigate(func(e *mygo.NavigateEvent) {
			if !trusted(e.URL) {
				e.PreventDefault()
			}
		})
		w.Page().SetWindowOpenHandler(func(r mygo.WindowOpenRequest) *mygo.WindowOptions {
			if r.UserInitiated && external(r.URL) {
				go mygo.Shell.OpenExternal(r.URL)
			}
			return nil
		})
		setupTray(w)
	})
	return mygo.App.Run()
}

func setupTray(w *mygo.Window) {
	show := func() {
		w.Show()
		if w.IsMinimized() {
			w.Restore()
		}
		w.Focus()
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID: "agenthub", Icon: icon, ToolTip: "AgentHub",
		Menu: mygo.NewMenu([]*mygo.MenuItem{
			{ID: "show", Label: "Show AgentHub", Click: func(*mygo.MenuItem, *mygo.Window) { show() }},
			{ID: "hide", Label: "Hide", Click: func(*mygo.MenuItem, *mygo.Window) { w.Hide() }},
			{ID: "quit", Label: "Quit", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
		}),
	})
	if err != nil {
		log.Printf("tray unavailable: %v", err)
		return
	}
	tray.OnClick(show)
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { tray.Destroy() })
}
