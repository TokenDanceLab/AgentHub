package main

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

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
	if err != nil || !strings.EqualFold(u.Scheme, "http") || u.Opaque != "" || u.User != nil || u.Port() == "" {
		return "", "", errors.New("--dev-url must be a loopback http://127.0.0.1:<port> or http://localhost:<port> URL")
	}
	host := strings.ToLower(u.Hostname())
	if host != "127.0.0.1" && host != "localhost" {
		return "", "", errors.New("--dev-url only permits loopback hosts (127.0.0.1 or localhost)")
	}
	origin := "http://" + strings.ToLower(u.Host)
	target := origin + u.RequestURI()
	if u.Fragment != "" {
		target += "#" + u.EscapedFragment()
	}
	return target, origin, nil
}

const (
	windowDefaultWidth  = 1360
	windowDefaultHeight = 880
	windowMinWidth      = 800
	windowMinHeight     = 580
)

func fitWindowSize(workWidth, workHeight int) (int, int) {
	width, height := windowDefaultWidth, windowDefaultHeight
	if workWidth > 0 {
		width = min(width, workWidth)
	}
	if workHeight > 0 {
		height = min(height, workHeight)
	}
	return max(width, windowMinWidth), max(height, windowMinHeight)
}

func parseFolderArgument(args []string, demo bool) (string, error) {
	if len(args) > 1 {
		return "", errors.New("unexpected positional arguments: expected at most one folder")
	}
	if len(args) == 0 {
		return "", nil
	}
	if demo {
		return "", errors.New("--demo cannot be combined with a folder argument")
	}
	folder, err := existingDir(args[0])
	if err != nil {
		return "", errors.New("folder does not exist or is not a directory")
	}
	return folder, nil
}

var errEngineLocked = errors.New("AgentHub is already running")

func isEngineLocked(err error) bool {
	return err != nil && strings.Contains(err.Error(), "ENGINE_LOCKED")
}

const alreadyRunningMessage = "AgentHub is already running. Switch to the existing AgentHub window instead of starting a second copy."

func handleStartError(err error, notify func(title, body string) error, stderr io.Writer) error {
	if !errors.Is(err, errEngineLocked) {
		return err
	}
	if notify != nil && notify(desktopAppName, alreadyRunningMessage) == nil {
		return nil
	}
	fmt.Fprintln(stderr, alreadyRunningMessage)
	return nil
}

func start(ctx context.Context, fs *flag.FlagSet, args []string) (*HostService, error) {
	demo := fs.Bool("demo", false, "Run an isolated local demo")
	devURL := fs.String("dev-url", "", "Load UI from a loopback Vite dev server (e.g. http://127.0.0.1:5173)")
	opts := embedded.Options{AllowedOrigins: []string{webOrigin()}}
	opts.BindHostFlags(fs)
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	folder, err := parseFolderArgument(fs.Args(), *demo)
	if err != nil {
		return nil, err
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
		openFile:       openOSFile,
		openTerm:       openOSTerminal,
		notify:         showNativeNotification,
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
		if isEngineLocked(err) {
			return nil, fmt.Errorf("%w: %v", errEngineLocked, err)
		}
		return nil, err
	}
	if folder != "" {
		registerCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		project, err := inst.AllowAndRegisterProject(registerCtx, folder)
		cancel()
		if err != nil {
			_ = inst.Shutdown(nil)
			return nil, fmt.Errorf("register folder: %w", err)
		}
		h.openedFolder = project.WorkspaceRoot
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
		return handleStartError(err, showNativeNotification, os.Stderr)
	}
	defer func() { err = errors.Join(err, h.Shutdown(nil)) }()
	mygo.App.SetName(desktopAppName)
	if h.dataDir != "" {
		mygo.App.SetWindowStateStore(newWindowStateStore(h.dataDir))
	}
	mygo.SetFrontend(embedded.UIFS())
	mygo.BindAs("HostService", h)
	mygo.App.WhenReady(func() {
		startURL := workbenchURL
		if h.launchURL != "" {
			startURL = h.launchURL
		}
		workArea := mygo.Screen.PrimaryDisplay().WorkArea
		width, height := fitWindowSize(workArea.Width, workArea.Height)
		w := mygo.NewWindow(mygo.WindowOptions{
			Title: desktopAppName, URL: startURL, Width: width, Height: height, MinWidth: windowMinWidth, MinHeight: windowMinHeight,
			Frameless: true, BackgroundColor: "#1a1a20", StateKey: "main",
		})
		w.Page().OnPageTitleUpdated(func(e *mygo.TitleEvent) { e.PreventDefault() })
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
		tray := setupTray(w, watchRenderer(w, startURL))
		h.attachDesktop(w, tray)
	})
	return mygo.App.Run()
}

func setupTray(w *mygo.Window, recovery *renderRecovery) *mygo.Tray {
	show := func() {
		w.Show()
		if w.IsMinimized() {
			w.Restore()
		}
		w.Focus()
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID: "agenthub", Icon: icon, ToolTip: desktopAppName,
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
		return nil
	}
	tray.OnClick(show)
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { tray.Destroy() })
	return tray
}
