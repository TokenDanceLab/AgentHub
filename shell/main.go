package main

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"log"
	"net/url"
	"os"
	"runtime"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/embedded"
	"github.com/egoist/mygo"
)

//go:embed icon.png
var icon []byte

var version = "dev"

const (
	frontend     = "mygo://localhost"
	workbenchURL = frontend + "/"
)

func webOrigin() string {
	if runtime.GOOS == "windows" {
		return "http://mygo.localhost"
	}
	return frontend
}

func parseLoopbackDevURL(raw string) (string, string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "http" || u.User != nil || u.Port() == "" {
		return "", "", errors.New("--dev-url must be a loopback http://127.0.0.1:<port> or http://localhost:<port> URL")
	}
	host := strings.ToLower(u.Hostname())
	if host != "127.0.0.1" && host != "localhost" {
		return "", "", errors.New("--dev-url only permits loopback hosts (127.0.0.1 or localhost)")
	}
	origin := "http://" + u.Host
	target := origin + "/"
	if u.Path != "" && u.Path != "/" {
		target = origin + u.Path
	}
	return target, origin, nil
}

func start(ctx context.Context, fs *flag.FlagSet, args []string) (*HostService, error) {
	demo := fs.Bool("demo", false, "Run an isolated local demo")
	devURL := fs.String("dev-url", "", "Load UI from a loopback Vite dev server (e.g. http://127.0.0.1:5173)")
	opts := embedded.Options{AllowedOrigins: []string{webOrigin()}}
	opts.BindHostFlags(fs)
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() != 0 {
		return nil, errors.New("unexpected positional argument")
	}
	if *demo && (opts.DataDir != "" || opts.HarnessConfig != "") {
		return nil, errors.New("--demo cannot be combined with --data-dir or --harnesses")
	}
	var launchURL, devOrigin string
	if strings.TrimSpace(*devURL) != "" {
		var err error
		launchURL, devOrigin, err = parseLoopbackDevURL(*devURL)
		if err != nil {
			return nil, err
		}
		opts.AllowedOrigins = append(opts.AllowedOrigins, devOrigin)
	}
	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" && !*demo {
		dataDir = embedded.DefaultDataDir()
	}
	h := &HostService{
		allowedOrigins: opts.AllowedOrigins,
		devOrigin:      devOrigin,
		launchURL:      launchURL,
		appVersion:     version,
		dataDir:        dataDir,
		caller:         callerURL,
		pick:           pickDirectory,
		open:           mygo.Shell.OpenExternal,
		openDir:        openOSDirectory,
		openTerm:       openOSTerminal,
		demo:           *demo,
	}
	if *demo {
		d, err := embedded.StartDemo(ctx, embedded.DemoOptions{AllowedOrigins: opts.AllowedOrigins})
		if err != nil {
			return nil, err
		}
		h.engine, h.threadID = d.Instance, d.ThreadID
		return h, nil
	}

	if opts.DataDir != "" {
		if info, err := os.Stat(strings.TrimSpace(opts.DataDir)); err == nil && !info.IsDir() {
			return nil, errors.New("--data-dir must be a directory")
		}
	}
	inst, err := embedded.Start(ctx, opts)
	if err != nil {
		return nil, err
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
	defer func() { err = errors.Join(err, h.Shutdown(nil)) }()
	mygo.App.SetName("AgentHub")
	mygo.SetFrontend(embedded.UIFS())
	mygo.BindAs("HostService", h)
	mygo.App.WhenReady(func() {
		startURL := workbenchURL
		if h.launchURL != "" {
			startURL = h.launchURL
		}
		w := mygo.NewWindow(mygo.WindowOptions{
			Title: "AgentHub", URL: startURL, Width: 1360, Height: 880, MinWidth: 800, MinHeight: 580,
			Frameless: true, BackgroundColor: "#1a1a20", StateKey: "main",
		})
		w.Page().OnWillNavigate(func(e *mygo.NavigateEvent) {
			if !h.isTrustedCaller(e.URL) {
				e.PreventDefault()
			}
		})
		w.Page().SetWindowOpenHandler(func(r mygo.WindowOpenRequest) *mygo.WindowOptions {
			if r.UserInitiated && external(r.URL) {
				go mygo.Shell.OpenExternal(r.URL)
			}
			return nil
		})
		setupTray(w, watchRenderer(w))
	})
	return mygo.App.Run()
}

func setupTray(w *mygo.Window, recovery *renderRecovery) {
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
			recovery.retry,
			{ID: "hide", Label: "Hide", Click: func(*mygo.MenuItem, *mygo.Window) { w.Hide() }},
			{ID: "quit", Label: "Quit", Click: func(*mygo.MenuItem, *mygo.Window) {
				recovery.stop() // Quit posts the quit sequence to the UI thread.
				mygo.App.Quit()
			}},
		}),
	})
	if err != nil {
		log.Printf("tray unavailable: %v", err)
		return
	}
	tray.OnClick(show)
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { tray.Destroy() })
}
