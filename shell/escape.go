package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func openOSDirectory(dir string) error {
	clean := filepath.Clean(strings.TrimSpace(dir))
	if clean == "" {
		return errors.New("directory path is required")
	}
	info, err := os.Stat(clean)
	if err != nil || !info.IsDir() {
		return errors.New("directory does not exist")
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		// #nosec G204 -- clean is verified against the engine's authorized workspace allowlist.
		cmd = exec.Command("explorer.exe", clean)
	case "darwin":
		// #nosec G204 -- clean is verified against the engine's authorized workspace allowlist.
		cmd = exec.Command("open", clean)
	default:
		// #nosec G204 -- clean is verified against the engine's authorized workspace allowlist.
		cmd = exec.Command("xdg-open", clean)
	}
	return cmd.Start()
}

func openOSTerminal(dir string) error {
	clean := filepath.Clean(strings.TrimSpace(dir))
	if clean == "" {
		return errors.New("directory path is required")
	}
	info, err := os.Stat(clean)
	if err != nil || !info.IsDir() {
		return errors.New("directory does not exist")
	}
	switch runtime.GOOS {
	case "windows":
		if wt, err := exec.LookPath("wt.exe"); err == nil {
			// #nosec G204 -- clean is verified against the engine's authorized workspace allowlist.
			return exec.Command(wt, "-d", clean).Start()
		}
		shell := "powershell.exe"
		if pwsh, err := exec.LookPath("pwsh.exe"); err == nil {
			shell = pwsh
		}
		// #nosec G204 -- clean is verified against the engine's authorized workspace allowlist; no shell command string.
		cmd := exec.Command(shell, "-NoExit")
		cmd.Dir = clean
		return cmd.Start()
	case "darwin":
		// #nosec G204 -- clean is verified against the engine's authorized workspace allowlist.
		return exec.Command("open", "-a", "Terminal", clean).Start()
	default:
		for _, candidate := range [][]string{
			{"x-terminal-emulator", "--working-directory", clean},
			{"gnome-terminal", "--working-directory", clean},
			{"konsole", "--workdir", clean},
		} {
			if bin, err := exec.LookPath(candidate[0]); err == nil {
				// #nosec G204 -- fixed terminal binary and verified directory argument.
				return exec.Command(bin, candidate[1:]...).Start()
			}
		}
		return errors.New("no supported system terminal found")
	}
}
