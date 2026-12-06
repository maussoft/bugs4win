//go:build !windows

package report

import "errors"

// Open opens the report dialog of bugs4win, which only exists on Windows.
func Open(app, version string) error { return errors.New("bugs4win runs on Windows only") }

// Executable finds bugs4win.exe, which only exists on Windows.
func Executable() (string, error) { return "", errors.New("bugs4win runs on Windows only") }

func notify() {}
