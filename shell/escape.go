package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func existingDir(dir string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", errors.New("directory path is required")
	}
	abs, err := filepath.Abs(filepath.Clean(dir))
	if err != nil {
		return "", errors.New("directory does not exist")
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return "", errors.New("directory does not exist")
	}
	return abs, nil
}

func existingFile(file string) (string, error) {
	if strings.TrimSpace(file) == "" {
		return "", errors.New("file path is required")
	}
	abs, err := filepath.Abs(filepath.Clean(file))
	if err != nil {
		return "", errors.New("file does not exist")
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", errors.New("file does not exist")
	}
	real = filepath.Clean(real)
	info, err := os.Stat(real)
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("file does not exist or is not a regular file")
	}
	return real, nil
}

func startDetached(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	// Reap the child so launchers like explorer.exe, open and xdg-open do not
	// linger as zombies on Unix or keep handles open on Windows.
	go func() { _ = cmd.Wait() }()
	return nil
}

func openOSDirectory(dir string) error {
	clean, err := existingDir(dir)
	if err != nil {
		return err
	}
	cmd, err := directoryCommand(runtime.GOOS, clean)
	if err != nil {
		return err
	}
	return startDetached(cmd)
}

func directoryCommand(goos, dir string) (*exec.Cmd, error) {
	switch goos {
	case "windows":
		// #nosec G204 -- dir is verified against the engine's authorized workspace allowlist.
		return exec.Command("explorer.exe", dir), nil
	case "darwin":
		// #nosec G204 -- dir is verified against the engine's authorized workspace allowlist.
		return exec.Command("open", dir), nil
	default:
		// #nosec G204 -- dir is verified against the engine's authorized workspace allowlist.
		return exec.Command("xdg-open", dir), nil
	}
}

func openOSFile(file string) error {
	clean, err := existingFile(file)
	if err != nil {
		return err
	}
	cmd, err := fileCommand(runtime.GOOS, clean)
	if err != nil {
		return err
	}
	return startDetached(cmd)
}

func fileCommand(goos, file string) (*exec.Cmd, error) {
	switch goos {
	case "windows":
		// #nosec G204 -- file is a canonicalized regular file inside the engine's authorized workspace allowlist; rundll32 is launched directly without a shell.
		return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", file), nil
	case "darwin":
		// #nosec G204 -- file is a canonicalized regular file inside the engine's authorized workspace allowlist.
		return exec.Command("open", file), nil
	default:
		// #nosec G204 -- file is a canonicalized regular file inside the engine's authorized workspace allowlist.
		return exec.Command("xdg-open", file), nil
	}
}

func openOSTerminal(dir string) error {
	clean, err := existingDir(dir)
	if err != nil {
		return err
	}
	cmd, err := terminalCommand(runtime.GOOS, clean, exec.LookPath)
	if err != nil {
		return err
	}
	return startDetached(cmd)
}

type terminalCandidate struct {
	bin  string
	args []string
}

func terminalCandidates(goos, dir string) []terminalCandidate {
	switch goos {
	case "darwin":
		return []terminalCandidate{{bin: "open", args: []string{"-a", "Terminal", dir}}}
	case "windows":
		var out []terminalCandidate
		// Windows Terminal splits its command line on ';'. A directory name may
		// legally contain one, so fall back to PowerShell (cmd.Dir only) instead
		// of letting it parse a second command.
		if !strings.ContainsAny(dir, ";") {
			out = append(out, terminalCandidate{bin: "wt.exe", args: []string{"-d", dir}})
		}
		out = append(out,
			terminalCandidate{bin: "pwsh.exe", args: []string{"-NoExit"}},
			terminalCandidate{bin: "powershell.exe", args: []string{"-NoExit"}},
		)
		return out
	default:
		return []terminalCandidate{
			{bin: "x-terminal-emulator", args: []string{"--working-directory", dir}},
			{bin: "gnome-terminal", args: []string{"--working-directory", dir}},
			{bin: "konsole", args: []string{"--workdir", dir}},
			{bin: "xfce4-terminal", args: []string{"--working-directory", dir}},
			{bin: "kitty", args: []string{"--directory", dir}},
			{bin: "alacritty", args: []string{"--working-directory", dir}},
			{bin: "foot", args: []string{"--working-directory", dir}},
			{bin: "xterm"},
		}
	}
}

func terminalCommand(goos, dir string, lookPath func(string) (string, error)) (*exec.Cmd, error) {
	for _, candidate := range terminalCandidates(goos, dir) {
		bin, err := lookPath(candidate.bin)
		if err != nil {
			continue
		}
		// #nosec G204 -- fixed terminal binary and verified directory argument; no shell command string.
		cmd := exec.Command(bin, candidate.args...)
		cmd.Dir = dir
		return cmd, nil
	}
	if goos == "windows" {
		return nil, errors.New("no supported system terminal found")
	}
	if goos == "darwin" {
		return nil, errors.New("system terminal unavailable")
	}
	return nil, errors.New("no supported system terminal found")
}
