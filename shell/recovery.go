package main

import (
	"log"

	"github.com/egoist/mygo"
)

// A successful navigation can still crash immediately. Keep the budget for
// the lifetime of the window, including across user-initiated retries.
const maxAutoReloads = 2

type recoveryState uint8

const (
	idle recoveryState = iota
	queued
	loading
	dismissed
	stopped
)

// All callbacks run on MyGo's UI thread, including during a modal dialog.
type renderRecovery struct {
	post     func(func())
	loadURL  func(string) error
	confirm  func() bool
	retry    *mygo.MenuItem
	entry    string
	attempts int
	state    recoveryState
}

func recoverableCrash(reason string) bool {
	// Windows WebView2 reports "browser-exited"/"crashed"; WebKitGTK reports
	// "crashed"/"exceeded memory limit"; WKWebView reports "terminated".
	switch reason {
	case "browser-exited", "crashed", "exceeded memory limit", "terminated":
		return true
	}
	return false
}

func watchRenderer(w *mygo.Window, entry string) *renderRecovery {
	r := newRenderRecovery(mygo.App.WhenReady, w.Page().LoadURL, func() bool {
		result, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent: w, Type: mygo.MessageWarning, Title: "AgentHub",
			Message: "The workbench could not be restored.",
			Detail:  "The local engine is still running. Retry to reconnect this window without restarting tasks or answering pending approvals.",
			Buttons: []string{"Retry", "Cancel"}, CancelButton: 1,
		})
		return err == nil && result.Button == 0
	})
	if entry != "" {
		r.entry = entry
	}
	w.Page().OnRenderProcessGone(r.gone)
	w.Page().OnDidFinishLoad(r.loaded)
	w.Page().OnDidFailLoad(r.failed)
	w.OnClose(func(e *mygo.CloseEvent) {
		if e == nil || !e.DefaultPrevented() {
			r.stop()
		}
	})
	off := mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { r.stop() })
	w.OnClosed(func() {
		r.stop()
		off()
	})
	return r
}

func newRenderRecovery(post func(func()), loadURL func(string) error, confirm func() bool) *renderRecovery {
	r := &renderRecovery{post: post, loadURL: loadURL, confirm: confirm, entry: workbenchURL}
	// WebView2 controller creation can fail without a navigation event.
	// Keep a native retry available until the workbench actually loads.
	r.retry = &mygo.MenuItem{
		ID: "retry", Label: "Retry workbench", Hidden: true,
		Click: func(*mygo.MenuItem, *mygo.Window) {
			if r.state == loading || r.state == dismissed {
				r.reload()
			}
		},
	}
	return r
}

func (r *renderRecovery) stop() { r.state = stopped }

func (r *renderRecovery) gone(reason string) {
	if recoverableCrash(reason) {
		r.schedule(reason)
	}
}

func (r *renderRecovery) loaded() {
	if r.state == loading {
		r.state = idle
		r.retry.SetVisible(false)
		log.Print("workbench: page loaded after renderer loss")
	}
}

func (r *renderRecovery) failed(*mygo.LoadError) {
	if r.state == loading {
		r.schedule("reload-failed")
	}
}

func (r *renderRecovery) schedule(reason string) {
	if r.state != idle && r.state != loading {
		return
	}
	log.Printf("workbench: %s", reason)
	r.state = queued
	r.retry.SetVisible(true)
	// WhenReady posts even on the UI thread. Leave WebView2's event before
	// navigating or running a native dialog's nested event loop.
	r.post(func() {
		if r.state != queued {
			return
		}
		if r.attempts < maxAutoReloads {
			r.attempts++
			log.Printf("workbench: automatic reload %d/%d", r.attempts, maxAutoReloads)
		} else {
			log.Print("workbench: waiting for a manual retry")
			retry := r.confirm()
			if r.state == stopped {
				return
			}
			if !retry {
				r.state = dismissed
				return
			}
		}
		r.reload()
	})
}

func (r *renderRecovery) reload() {
	r.state = loading
	// LoadURL recreates a lost renderer in this window. Always start a fresh
	// navigation to the trusted entry point, never replay history.
	if err := r.loadURL(r.entry); err != nil {
		r.schedule("reload-failed")
	}
}
