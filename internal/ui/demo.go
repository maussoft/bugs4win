//go:build windows

package ui

import (
	"github.com/maussoft/bugs4win/internal/apps"
	"github.com/maussoft/bugs4win/internal/config"
	"github.com/maussoft/bugs4win/internal/issue"
	"github.com/maussoft/bugs4win/internal/replies"
	"github.com/maussoft/bugs4win/internal/token"
	"github.com/rodrigocfd/windigo/co"
)

// With --demo bugs4win opens a report that is made up, to make a screenshot
// without what is on this computer. The settings, the sign-in and the saved
// crashes are not read, nothing is saved and nothing is sent. It can run
// next to the real one.

func (a *App) demoState() {
	a.demo = true
	a.cfg = config.Default()
	a.session, a.replies = &token.Session{}, &replies.Tracker{}
	a.windowsV = "Windows 11 25H2 (build 26200.7462), amd64"
	initTheme()
	a.draft = &draft{
		req: request{app: "note4win", kind: issue.Bug}, app: "note4win", kind: issue.Bug,
		title: "Find skips the last line",
		desc: "Find does not look at the last line of a file.\n\n" +
			"1. Open a file that does not end with a new line\n" +
			"2. Search for a word that is only on the last line\n" +
			"3. It says that the word cannot be found",
	}
}

// detect finds the programs of the series on this computer; the demo has a
// list of its own.
func (a *App) detect() []apps.App {
	if !a.demo {
		return apps.Detect()
	}
	const dir = `C:\Users\sam\AppData\Local\Programs\`
	return apps.Merge([]apps.App{
		{Name: "calc4win", Version: "0.1.9", Exe: dir + "calc4win.exe"},
		{Name: "note4win", Version: "0.1.16", Exe: dir + "note4win.exe", Running: true},
		{Name: "pdf4win", Version: "0.1.7", Exe: dir + "pdf4win.exe"},
	})
}

func (a *App) demoRefuses() {
	a.msgBox("This is the demo of "+appName+": nothing is recorded or sent.", co.MB_ICONINFORMATION)
}
