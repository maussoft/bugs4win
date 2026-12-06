// Package report connects a program of the 4win series to bugs4win. It has
// no dependencies besides the standard library and golang.org/x/sys, so
// every program can import it.
//
// A crash is saved on the computer and nothing more:
//
//	defer func() {
//		if r := recover(); r != nil {
//			report.SaveCrash("note4win", version, r, debug.Stack())
//			...
//		}
//	}()
//
// bugs4win shows the crash and offers to report it. Nothing leaves the
// computer until the user has seen the report and pressed Submit.
//
// A "Report a problem" item in a Help menu calls Open, which opens the
// report dialog of bugs4win for the program.
package report

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Crash is a saved crash of a program.
type Crash struct {
	App     string    `json:"app"`
	Version string    `json:"version"`
	Time    time.Time `json:"time"`
	Message string    `json:"message"` // what the panic was called with
	Stack   string    `json:"stack"`
	Arch    string    `json:"arch"` // GOARCH of the program

	// File is where the crash is saved; it is not in the file itself.
	File string `json:"-"`
}

// maxStack is the most of a stack trace that is kept.
const maxStack = 32 << 10

// Dir returns the folder of the saved crashes:
// %LOCALAPPDATA%\bugs4win\crashes.
func Dir() (string, error) {
	base, err := os.UserCacheDir() // %LOCALAPPDATA% on Windows
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "bugs4win", "crashes"), nil
}

// SaveCrash saves a crash for bugs4win and tells bugs4win, when it is
// installed. Recovered is what recover returned and stack is debug.Stack.
// Errors are returned but can be ignored: the program is crashing anyway.
func SaveCrash(app, version string, recovered any, stack []byte) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	c := Crash{
		App:     app,
		Version: version,
		Time:    time.Now().UTC(),
		Message: fmt.Sprint(recovered),
		Stack:   string(stack),
		Arch:    runtime.GOARCH,
	}
	if _, err := Save(dir, c); err != nil {
		return err
	}
	notify()
	return nil
}

// Save writes a crash into dir and returns the file name.
func Save(dir string, c Crash) (string, error) {
	if !validApp(c.App) {
		return "", fmt.Errorf("report: invalid program name %q", c.App)
	}
	if len(c.Stack) > maxStack {
		c.Stack = c.Stack[:maxStack] + "\n... (cut off)"
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return "", err
	}
	name := c.App + "-" + strconv.FormatInt(c.Time.UnixNano(), 10) + ".json"
	tmp := filepath.Join(dir, name+".tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return path, nil
}

// List reads the saved crashes in dir, the oldest first. Files that cannot
// be read are left out.
func List(dir string) ([]Crash, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var crashes []Crash
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var c Crash
		if json.Unmarshal(data, &c) != nil || !validApp(c.App) {
			continue
		}
		c.File = path
		crashes = append(crashes, c)
	}
	slices.SortFunc(crashes, func(a, b Crash) int { return a.Time.Compare(b.Time) })
	return crashes, nil
}

// Remove deletes a saved crash.
func Remove(c Crash) error {
	if c.File == "" {
		return nil
	}
	err := os.Remove(c.File)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// validApp accepts names like note4win: lower case letters and digits,
// which is also what keeps a name safe in a file name and a URL.
func validApp(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for _, r := range name {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}
