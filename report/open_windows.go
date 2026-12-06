//go:build windows

package report

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

// Open opens the report dialog of bugs4win for a program. It returns an
// error when bugs4win is not installed; the caller can then open the
// issues page of the program in the browser instead.
func Open(app, version string) error {
	if !validApp(app) {
		return errors.New("report: invalid program name")
	}
	exe, err := Executable()
	if err != nil {
		return err
	}
	args := []string{"--report", app}
	if version != "" {
		args = append(args, "--version", version)
	}
	return start(exe, args...)
}

// Executable finds bugs4win.exe: through App Paths, which the installer
// writes, or in its install folder.
func Executable() (string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\App Paths\bugs4win.exe`, registry.QUERY_VALUE)
	if err == nil {
		path, _, err := k.GetStringValue("")
		k.Close()
		if err == nil && fileExists(path) {
			return path, nil
		}
	}
	path := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "bugs4win", "bugs4win.exe")
	if fileExists(path) {
		return path, nil
	}
	return "", errors.New("bugs4win is not installed")
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func start(exe string, args ...string) error {
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// notify tells bugs4win that a crash was saved. A running bugs4win shows
// it at once; otherwise bugs4win starts and shows it.
func notify() {
	if exe, err := Executable(); err == nil {
		start(exe, "--crashes")
	}
}
