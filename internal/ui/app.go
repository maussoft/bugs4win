//go:build windows

package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/maussoft/bugs4win/internal/apps"
	"github.com/maussoft/bugs4win/internal/config"
	"github.com/maussoft/bugs4win/internal/issue"
	"github.com/maussoft/bugs4win/internal/replies"
	"github.com/maussoft/bugs4win/internal/token"
	"github.com/maussoft/bugs4win/report"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
	"golang.org/x/sys/windows"
)

const (
	appName = "bugs4win"
	repoURL = "https://github.com/maussoft/bugs4win"
	author  = "Maussoft B.V."

	// The icons, RT_GROUP_ICON in winres/winres.json.
	iconApp        = 1 // a blue bug: the program, and the tray icon
	iconAlert      = 2 // a red bug: there are crashes to look at
	iconReply      = 3 // with an orange dot: there are new replies
	iconAlertReply = 4 // both

	wmTray = co.WM_APP + 1 // from the tray icon
	wmRun  = co.WM_APP + 2 // run what post queued

	timerScan    = 1 // look for new crashes
	timerTray    = 2 // try again to add the tray icon
	timerReplies = 3 // look for new replies on GitHub
	timerSoon    = 4 // the first look for replies, after a start or sign-in

	scanEvery    = 3000           // milliseconds
	repliesEvery = 60 * 60 * 1000 // an hour
	repliesSoon  = 15 * 1000

	// copyDataID marks the WM_COPYDATA of a second bugs4win.
	copyDataID = 0xB4057
)

// Messages and their arguments that windigo has no names for.
const (
	wmLButtonUp         = 0x0202
	wmRButtonUp         = 0x0205
	wmContextMenu       = 0x007B
	ninBalloonUserClick = 0x0405
)

// Menu commands. The lists take a range each.
const (
	cmdBug uint16 = 100 + iota
	cmdRecord
	cmdFeature
	cmdFeedback
	cmdDiscard
	cmdMyReports
	cmdReadAll
	cmdSignIn
	cmdSignOut
	cmdAutostart
	cmdUpdate
	cmdAbout
	cmdQuit

	cmdCrash     uint16 = 1000 // + the index of a crash: report it
	cmdApp       uint16 = 2000 // + the index of an app: report on it
	cmdIssues    uint16 = 3000 // + the index of an app: open its issues page
	cmdReply     uint16 = 4000 // + the index of an issue with new replies: open it
	cmdRecordApp uint16 = 5000 // + the index of an app: record it
	maxItems            = 500
)

// App is the program: the tray icon, the crash watch and the dialogs.
type App struct {
	wnd      *ui.Main // hidden, receives the messages
	version  string
	cfg      *config.Settings
	cfgDir   string
	demo     bool // a made-up report that is not sent, and nothing is saved
	crashDir string
	session  *token.Session

	crashes []report.Crash
	seen    map[string]bool // crash files that were announced
	replies *replies.Tracker
	polling bool // a look for replies is under way

	// What the last notification was about: a crash file, or an issue
	// with new replies.
	balloonCrash string
	balloonReply *replies.Thread
	draft        *draft // a report that was closed without sending
	windowsV     string // the Windows version, read once

	// What other goroutines need to reach the window.
	hwnd    atomic.Uintptr
	queueMu sync.Mutex
	queue   []func()

	tray tray

	// The dialogs that are open, the innermost last, and how many things
	// are open at all that the user has to answer first.
	modals   []*ui.Modal
	blocked  int
	menuOpen bool
}

// Options are the command line arguments.
type Options struct {
	// Autostart tells that Windows started the program when the user
	// signed in: nothing is shown, and it ends when that is switched off.
	Autostart bool `json:"autostart,omitempty"`
	// Report opens the report dialog for a program, with its version.
	Report  string `json:"report,omitempty"`
	Version string `json:"version,omitempty"`
	// Record opens the dialog to record a problem with a program.
	Record string `json:"record,omitempty"`
	// Crashes looks for saved crashes at once; report.SaveCrash uses it.
	Crashes bool `json:"crashes,omitempty"`
	// Demo opens a report that is made up, for screenshots. Nothing is sent,
	// read or saved.
	Demo bool `json:"-"`
}

// Run starts bugs4win and shows the tray icon. It returns the exit code
// when the user quits.
func Run(version string, opts Options) int {
	a := &App{version: version, seen: map[string]bool{}}
	if opts.Demo {
		a.demoState()
		return a.run(false, opts)
	}
	a.cfgDir, _ = config.Dir()
	var first bool
	a.cfg, first = config.Load(a.cfgDir)
	if !singleInstance() {
		if !forward(opts) && !opts.Autostart && !opts.Crashes {
			win.HWND(0).MessageBox(appName+" is already running. Its icon, a bug, is in the notification area of the taskbar.",
				appName, co.MB_ICONINFORMATION)
		}
		return 0
	}
	if opts.Autostart && !a.cfg.Autostart {
		return 0
	}
	initTheme()
	a.crashDir, _ = report.Dir()
	a.session = token.NewSession(a.cfgDir)
	a.replies = replies.Load(a.cfgDir)
	return a.run(first, opts)
}

// run makes the window and handles its messages until the user quits.
func (a *App) run(first bool, opts Options) int {
	title := appName
	if a.demo {
		title += " demo" // forward must not find it
	}
	a.wnd = ui.NewMain(ui.OptsMain().
		Title(title).
		ClassName(appName).
		ClassIconId(iconApp).
		Style(co.WS_POPUP).
		ExStyle(co.WS_EX_TOOLWINDOW).
		Size(0, 0).
		CmdShow(co.SW_HIDE))
	a.events(first, opts)
	return a.wnd.RunAsMain()
}

// singleInstance reports whether this is the only bugs4win of the session.
// The mutex is kept until the program ends.
func singleInstance() bool {
	_, err := windows.CreateMutex(nil, false, utf16Ptr(`Local\`+appName))
	return !errors.Is(err, windows.ERROR_ALREADY_EXISTS)
}

// forward gives the command line to the bugs4win that is running. A start
// without arguments asks it to open the report dialog.
func forward(opts Options) bool {
	h, ok := win.FindWindow(win.ClassNameStr(appName), appName)
	if !ok {
		return false
	}
	if opts.Autostart {
		return true // it runs: nothing to do
	}
	data, _ := json.Marshal(opts)
	cds := win.COPYDATASTRUCT{DwData: copyDataID, CbData: uint32(len(data)), LpData: uintptr(unsafe.Pointer(&data[0]))}
	// The other window becomes the foreground one, so allow it.
	var pid uint32
	procGetWindowThreadProcessId.Call(uintptr(h), uintptr(unsafe.Pointer(&pid)))
	procAllowSetForegroundWindow.Call(uintptr(pid))
	ret, err := h.SendMessage(co.WM_COPYDATA, 0, win.LPARAM(unsafe.Pointer(&cds)))
	return err == nil && ret != 0
}

// post runs a function on the thread of the window, later.
func (a *App) post(fn func()) {
	a.queueMu.Lock()
	a.queue = append(a.queue, fn)
	a.queueMu.Unlock()
	if h := win.HWND(a.hwnd.Load()); h != 0 {
		h.PostMessage(wmRun, 0, 0)
	}
}

func (a *App) runQueue() {
	for {
		a.queueMu.Lock()
		if len(a.queue) == 0 {
			a.queueMu.Unlock()
			return
		}
		fn := a.queue[0]
		a.queue = a.queue[1:]
		a.queueMu.Unlock()
		fn()
	}
}

func (a *App) events(first bool, opts Options) {
	on := a.wnd.On()
	on.WmCreate(func(_ ui.WmCreate) int {
		h := a.wnd.Hwnd()
		a.hwnd.Store(uintptr(h))
		allowDark(h) // for the menu
		a.tray.load(h)
		a.scanCrashes()
		a.refresh()
		h.SetTimer(timerScan, scanEvery)
		h.SetTimer(timerReplies, repliesEvery)
		if a.session.SignedIn() {
			h.SetTimer(timerSoon, repliesSoon)
		}
		if first {
			a.saveSettings() // from now on it is not the first run
			if len(a.crashes) == 0 {
				a.tray.balloon(appName+" is running", "Click the bug in the notification area to report a problem or suggest an idea for a 4win program.")
			}
		}
		a.post(func() { a.handle(opts, false) })
		return 0
	})
	on.Wm(wmRun, func(ui.Wm) uintptr {
		a.runQueue()
		return 0
	})
	on.WmCopyData(func(p ui.WmCopyData) bool {
		cds := p.CopyDataStruct()
		if cds == nil || cds.DwData != copyDataID || cds.CbData == 0 || cds.CbData > 64<<10 {
			return false
		}
		var opts Options
		data := unsafe.Slice((*byte)(ptr(cds.LpData)), cds.CbData)
		if json.Unmarshal(data, &opts) != nil {
			return false
		}
		a.post(func() { a.handle(opts, true) }) // not here: the sender waits
		return true
	})
	on.Wm(wmTray, func(p ui.Wm) uintptr {
		switch uint32(p.LParam) & 0xffff {
		case wmLButtonUp, wmRButtonUp, wmContextMenu:
			a.showMenu()
		case ninBalloonUserClick:
			a.balloonClicked()
		}
		return 0
	})
	// Explorer started again, and its taskbar lost the icons.
	if created, err := win.RegisterWindowMessage("TaskbarCreated"); err == nil {
		on.Wm(created, func(ui.Wm) uintptr {
			a.tray.added = false
			a.refresh()
			return 0
		})
	}
	on.WmTimer(timerScan, func() {
		if a.scanCrashes() {
			a.refresh()
		}
	})
	on.WmTimer(timerReplies, a.checkReplies)
	on.WmTimer(timerSoon, func() {
		a.wnd.Hwnd().KillTimer(timerSoon)
		a.checkReplies()
	})
	on.WmTimer(timerTray, func() {
		a.wnd.Hwnd().KillTimer(timerTray)
		a.refresh()
	})
	on.Wm(co.WM_QUERYENDSESSION, func(ui.Wm) uintptr { return 1 })
	on.Wm(co.WM_ENDSESSION, func(p ui.Wm) uintptr {
		if p.WParam != 0 {
			a.wnd.Hwnd().DestroyWindow()
		}
		return 0
	})
	for _, msg := range []co.WM{wmSettingChange, co.WM_SYSCOLORCHANGE, co.WM_THEMECHANGED} {
		on.Wm(msg, func(p ui.Wm) uintptr {
			if loadTheme() {
				allowDark(a.wnd.Hwnd())
			}
			return a.wnd.Hwnd().DefWindowProc(p.Msg, p.WParam, p.LParam)
		})
	}
	on.WmDestroy(func() {
		a.wnd.Hwnd().KillTimer(timerScan)
		a.wnd.Hwnd().KillTimer(timerReplies)
		a.wnd.Hwnd().KillTimer(timerSoon)
		a.tray.remove()
		a.hwnd.Store(0)
	})
}

// handle does what the command line asks. Again is true when it came from
// a second start, which without arguments opens the report dialog.
func (a *App) handle(opts Options, again bool) {
	switch {
	case a.demo:
		if a.draft != nil {
			a.openReport(a.draft.req)
		}
	case opts.Crashes:
		if a.scanCrashes() {
			a.refresh()
		}
	case opts.Report != "":
		if !apps.IsSeries(opts.Report) {
			return
		}
		opts.Version = clip(strings.Join(strings.Fields(opts.Version), " "), 40)
		a.openReport(request{app: opts.Report, version: opts.Version, kind: issue.Bug})
	case opts.Record != "":
		if apps.IsSeries(opts.Record) && a.blocked == 0 && !a.menuOpen {
			a.recordProblem(opts.Record)
		}
	case again && !opts.Autostart:
		a.openReport(request{kind: issue.Bug})
	}
}

// openReport shows the report dialog, or brings the open dialog forward
// when there is one: one report at a time.
func (a *App) openReport(r request) {
	if a.blocked > 0 || a.menuOpen {
		if a.menuOpen {
			win.EndMenu()
		}
		if a.blocked > 0 {
			a.wnd.Hwnd().GetLastActivePopup().SetForegroundWindow()
			return
		}
	}
	a.showReport(r)
}

// scanCrashes reads the saved crashes and announces new ones. It reports
// whether the list changed.
func (a *App) scanCrashes() bool {
	if a.demo {
		return false
	}
	list, _ := report.List(a.crashDir)
	changed := len(list) != len(a.crashes)
	var fresh []report.Crash
	for i, c := range list {
		if i < len(a.crashes) && a.crashes[i].File != c.File {
			changed = true
		}
		if !a.seen[c.File] {
			a.seen[c.File] = true
			fresh = append(fresh, c)
		}
	}
	a.crashes = list
	if len(fresh) > 0 {
		last := fresh[len(fresh)-1]
		a.balloonCrash, a.balloonReply = last.File, nil
		title := last.App + " crashed"
		if len(fresh) > 1 {
			title = fmt.Sprintf("%d crashes of 4win programs", len(fresh))
		}
		a.tray.balloon(title, "Click here to look at it and report it, if you want. Nothing is sent unless you choose to.")
	}
	return changed
}

// balloonClicked opens what the last notification was about: an issue
// with new replies, a crash, or else the menu.
func (a *App) balloonClicked() {
	if th := a.balloonReply; th != nil {
		a.openThread(*th)
		return
	}
	for _, c := range a.crashes {
		if c.File == a.balloonCrash {
			a.openReport(request{app: c.App, version: c.Version, kind: issue.Bug, crash: &c})
			return
		}
	}
	a.showMenu()
}

func (a *App) saveSettings() {
	if a.demo {
		return
	}
	if err := a.cfg.Save(a.cfgDir); err != nil {
		a.msgBox("Could not save the settings.\n\n"+err.Error(), co.MB_ICONEXCLAMATION)
	}
}

// refresh shows the state in the tray icon.
func (a *App) refresh() {
	h := win.HWND(a.hwnd.Load())
	if h == 0 {
		return
	}
	var parts []string
	switch n := len(a.crashes); n {
	case 0:
	case 1:
		parts = append(parts, a.crashes[0].App+" crashed, not reported yet")
	default:
		parts = append(parts, fmt.Sprintf("%d crashes not reported yet", n))
	}
	newReplies := a.replyCount()
	switch newReplies {
	case 0:
	case 1:
		parts = append(parts, "1 new reply on your reports")
	default:
		parts = append(parts, fmt.Sprintf("%d new replies on your reports", newReplies))
	}
	tip := appName + ": report a problem or an idea"
	if len(parts) > 0 {
		tip = appName + "\n" + strings.Join(parts, "\n")
	}
	if !a.tray.show(len(a.crashes) > 0, newReplies > 0, tip) {
		h.SetTimer(timerTray, 2000) // the taskbar is not there yet
	}
}

// menuText makes a text safe for a menu, where & underlines a letter.
func menuText(s string) string { return strings.ReplaceAll(s, "&", "&&") }

// showMenu shows the menu of the tray icon and runs what was chosen.
func (a *App) showMenu() {
	h := a.wnd.Hwnd()
	if a.blocked > 0 { // a dialog is open: show that instead
		h.GetLastActivePopup().SetForegroundWindow()
		return
	}
	if a.menuOpen {
		return
	}
	a.scanCrashes()
	a.refresh()
	crashes := a.crashes
	if len(crashes) > maxItems {
		crashes = crashes[len(crashes)-maxItems:]
	}
	present := apps.Present(a.detect())
	if len(present) > maxItems {
		present = present[:maxItems]
	}

	menu, err := win.CreatePopupMenu()
	if err != nil {
		return
	}
	defer menu.DestroyMenu() // with the submenus
	appendMenu(menu, mfString, uintptr(cmdBug), "Report a &problem...")
	appendMenu(menu, mfString, uintptr(cmdRecord), "&Record a problem...")
	appendMenu(menu, mfString, uintptr(cmdFeature), "Suggest a &feature...")
	appendMenu(menu, mfString, uintptr(cmdFeedback), "Ask a &question or send feedback...")
	appendMenu(menu, mfSeparator, 0, "")

	if len(crashes) > 0 {
		for i := len(crashes) - 1; i >= 0; i-- { // the newest first
			c := crashes[i]
			text := fmt.Sprintf("Report the crash of %s, %s...", c.App, c.Time.Local().Format("2 Jan 15:04"))
			appendMenu(menu, mfString, uintptr(cmdCrash)+uintptr(i), menuText(text))
		}
		appendMenu(menu, mfString, uintptr(cmdDiscard), "&Discard the crash reports")
		appendMenu(menu, mfSeparator, 0, "")
	}

	programs, _ := win.CreatePopupMenu()
	for i, p := range present {
		sub, _ := win.CreatePopupMenu()
		appendMenu(sub, mfString, uintptr(cmdApp)+uintptr(i), "Report a problem or idea...")
		appendMenu(sub, mfString, uintptr(cmdIssues)+uintptr(i), "Open its issues on GitHub")
		appendMenu(sub, mfString, uintptr(cmdRecordApp)+uintptr(i), "Record a problem...")
		appendMenu(programs, mfPopup, uintptr(sub), menuText(p.Label()))
	}
	if len(present) == 0 {
		appendMenu(programs, mfString|mfGrayed, 0, "No 4win programs found")
	}
	appendMenu(menu, mfPopup, uintptr(programs), "4win p&rograms")
	threads := a.threads()
	if len(threads) > maxItems {
		threads = threads[:maxItems]
	}
	a.replyMenu(menu, threads)
	appendMenu(menu, mfSeparator, 0, "")

	if a.session.SignedIn() {
		appendMenu(menu, mfString|mfGrayed, 0, menuText("Signed in to GitHub as "+a.session.Login()))
		appendMenu(menu, mfString, uintptr(cmdSignOut), "Sign &out")
	} else {
		appendMenu(menu, mfString, uintptr(cmdSignIn), "&Sign in with GitHub...")
	}
	appendMenu(menu, mfSeparator, 0, "")
	auto := uintptr(mfString)
	if a.autostart() {
		auto |= mfChecked
	}
	appendMenu(menu, auto, uintptr(cmdAutostart), "Start with &Windows")
	appendMenu(menu, mfString, uintptr(cmdUpdate), "Check for &updates...")
	appendMenu(menu, mfString, uintptr(cmdAbout), "&About "+appName)
	appendMenu(menu, mfSeparator, 0, "")
	appendMenu(menu, mfString, uintptr(cmdQuit), "&Quit")

	// The window has to be in the foreground, or the menu does not close
	// when the user clicks next to it.
	pt, _ := win.GetCursorPos()
	h.SetForegroundWindow()
	a.menuOpen = true
	id, _ := menu.TrackPopupMenu(co.TPM_RETURNCMD|co.TPM_RIGHTBUTTON, int(pt.X), int(pt.Y), h)
	a.menuOpen = false
	h.PostMessage(co.WM_NULL, 0, 0)

	a.command(uint16(id), crashes, present, threads)
}

func (a *App) command(id uint16, crashes []report.Crash, present []apps.App, threads []replies.Thread) {
	slog.Debug("menu", "id", id)
	switch {
	case id >= cmdRecordApp && int(id-cmdRecordApp) < len(present):
		a.recordProblem(present[id-cmdRecordApp].Name)
	case id >= cmdReply && int(id-cmdReply) < len(threads):
		a.openThread(threads[id-cmdReply])
	case id == cmdReadAll:
		a.replies.MarkAllRead(time.Now())
		a.refresh()
	case id >= cmdIssues && int(id-cmdIssues) < len(present):
		shellOpen(a.wnd.Hwnd(), apps.IssuesURL(present[id-cmdIssues].Name))
	case id >= cmdApp && int(id-cmdApp) < len(present):
		a.showReport(request{app: present[id-cmdApp].Name, kind: issue.Bug})
	case id >= cmdCrash && int(id-cmdCrash) < len(crashes):
		c := crashes[id-cmdCrash]
		a.showReport(request{app: c.App, version: c.Version, kind: issue.Bug, crash: &c})
	case id == cmdBug:
		a.showReport(request{kind: issue.Bug})
	case id == cmdFeature:
		a.showReport(request{kind: issue.Feature})
	case id == cmdFeedback:
		a.showReport(request{kind: issue.Question})
	case id == cmdDiscard:
		a.discardCrashes(crashes)
	case id == cmdMyReports:
		shellOpen(a.wnd.Hwnd(), apps.MyIssuesURL)
	case id == cmdSignIn:
		a.signIn()
	case id == cmdSignOut:
		a.signOut()
	case id == cmdAutostart:
		if err := a.setAutostart(!a.autostart()); err != nil {
			a.msgBox("Could not change the start with Windows.\n\n"+err.Error(), co.MB_ICONEXCLAMATION)
		}
		a.saveSettings()
	case id == cmdRecord:
		a.recordProblem("")
	case id == cmdUpdate:
		a.checkForUpdates()
	case id == cmdAbout:
		a.showAbout()
	case id == cmdQuit:
		a.wnd.Hwnd().DestroyWindow()
	}
}

// discardCrashes deletes the saved crashes, after asking.
func (a *App) discardCrashes(crashes []report.Crash) {
	text := "Delete the saved crash report? Nothing was sent."
	if len(crashes) > 1 {
		text = fmt.Sprintf("Delete the %d saved crash reports? Nothing was sent.", len(crashes))
	}
	if a.msgBox(text, co.MB_YESNO|co.MB_ICONQUESTION) != co.ID_YES {
		return
	}
	for _, c := range crashes {
		report.Remove(c)
	}
	a.scanCrashes()
	a.refresh()
}

// signOut forgets the sign-in on this computer.
func (a *App) signOut() {
	text := "Sign out of GitHub?\n\n" + appName + " forgets the sign-in on this computer. " +
		"To also take away its access, revoke it on GitHub under Settings > Applications."
	if a.msgBox(text, co.MB_OKCANCEL|co.MB_ICONQUESTION) != co.ID_OK {
		return
	}
	if err := a.session.SignOut(); err != nil {
		a.msgBox("Could not delete the sign-in.\n\n"+err.Error(), co.MB_ICONEXCLAMATION)
		return
	}
	a.replies.Forget()
	a.refresh()
}
