//go:build windows

package ui

// The report dialog. What the user types and ticks is shown in a preview,
// which is exactly what is posted; nothing else is sent, and nothing is
// sent before the user presses Submit.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/maussoft/bugs4win/internal/apps"
	"github.com/maussoft/bugs4win/internal/github"
	"github.com/maussoft/bugs4win/internal/issue"
	"github.com/maussoft/bugs4win/internal/token"
	"github.com/maussoft/bugs4win/report"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

// request is what the report dialog opens with.
type request struct {
	app     string // "" for the last one
	version string // given by the program itself, wins over the exe's
	kind    issue.Kind
	crash   *report.Crash
}

func (r request) crashFile() string {
	if r.crash == nil {
		return ""
	}
	return r.crash.File
}

// draft is a report that was closed without sending; it comes back the
// next time, until bugs4win quits.
type draft struct {
	req         request
	app         string
	kind        issue.Kind
	title, desc string
}

func (d *draft) fits(r request) bool {
	return d.req.crashFile() == r.crashFile() && (r.app == "" || r.app == d.app)
}

func hint(k issue.Kind) string {
	switch k {
	case issue.Bug:
		return "What happened, and what did you expect? How can it be made to happen again?"
	case issue.Feature:
		return "What would you like, and what would you use it for?"
	case issue.Question:
		return "Your question:"
	}
	return "Your feedback:"
}

// crlf makes line ends that an edit box shows.
func crlf(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")
}

func (a *App) showReport(req request) {
	list := a.detect()
	if req.crash != nil {
		if _, ok := apps.Find(list, req.crash.App); !ok {
			list = apps.Merge(append(list, apps.App{Name: req.crash.App}))
		}
	}
	if req.app != "" && req.version != "" {
		for i := range list {
			if list[i].Name == req.app {
				list[i].Version = req.version
			}
		}
	}
	var restore *draft
	if a.draft != nil && a.draft.fits(req) {
		restore, a.draft = a.draft, nil
		req.app, req.kind = restore.app, restore.kind
	}
	if req.app == "" {
		req.app = a.cfg.LastApp
		if _, ok := apps.Find(list, req.app); !ok {
			req.app = ""
			if p := apps.Present(list); len(p) > 0 {
				req.app = p[0].Name
			}
		}
	}
	if a.windowsV == "" {
		a.windowsV = apps.WindowsVersion()
	}
	crashText := ""
	if c := req.crash; c != nil {
		home, _ := os.UserHomeDir()
		crashText = issue.Scrub(issue.CrashText(c.Message, c.Stack, c.Version, c.Arch, c.Time),
			home, os.Getenv("USERNAME"), os.Getenv("COMPUTERNAME"))
	}

	title := "Report to the makers of the 4win programs"
	if req.crash != nil {
		title = "Report the crash of " + req.crash.App
	}
	wnd := newModal(a.owner(), ui.OptsModal().Title(title).Size(ui.Dpi(600, 636)), 0)
	const x, w = 14, 572

	label(wnd, "Program", x, 17, 90, 20, 0)
	names := make([]string, len(list))
	sel := 0
	for i, p := range list {
		names[i] = p.Name
		if p.Name == req.app {
			sel = i
		}
	}
	appBox := ui.NewComboBox(wnd, ui.OptsComboBox().Position(ui.Dpi(110, 14)).Width(ui.DpiX(200)).
		CtrlStyle(co.CBS_DROPDOWNLIST).Texts(names...).Select(sel))
	label(wnd, "Kind", 334, 17, 46, 20, 0)
	kinds := make([]string, len(issue.Kinds))
	for i, k := range issue.Kinds {
		kinds[i] = k.String()
	}
	kindBox := ui.NewComboBox(wnd, ui.OptsComboBox().Position(ui.Dpi(384, 14)).Width(ui.DpiX(202)).
		CtrlStyle(co.CBS_DROPDOWNLIST).Texts(kinds...).Select(int(req.kind)))

	label(wnd, "Title", x, 51, 90, 20, 0)
	titleEdit := ui.NewEdit(wnd, ui.OptsEdit().Position(ui.Dpi(110, 48)).Width(ui.DpiX(476)).
		CtrlStyle(co.ES_AUTOHSCROLL))
	hintLabel := label(wnd, hint(req.kind), x, 82, w, 20, 0)
	descEdit := ui.NewEdit(wnd, ui.OptsEdit().Position(ui.Dpi(x, 104)).Width(ui.DpiX(w)).Height(ui.DpiY(128)).
		CtrlStyle(co.ES_MULTILINE|co.ES_WANTRETURN|co.ES_AUTOVSCROLL).
		WndStyle(co.WS_CHILD|co.WS_VISIBLE|co.WS_TABSTOP|co.WS_VSCROLL|co.WS_BORDER))

	addHead := label(wnd, "Add details: only what you tick is sent", x, 246, w, 20, 0)
	verBox := checkBox(wnd, "The &version of the program", x+12, 270, 210, false)
	verValue := label(wnd, "", 236, 274, 350, 20, co.SS_ENDELLIPSIS)
	winBox := checkBox(wnd, "The &Windows version", x+12, 296, 210, false)
	label(wnd, a.windowsV, 236, 300, 350, 20, co.SS_ENDELLIPSIS)
	crashBox := checkBox(wnd, "The &crash details", x+12, 322, 210, false)
	crashValue := "no crash"
	if c := req.crash; c != nil {
		crashValue = c.Time.Local().Format("2 Jan 2006 15:04") + ", without your user and computer name"
	}
	label(wnd, crashValue, 236, 326, 350, 20, co.SS_ENDELLIPSIS)

	prevHead := label(wnd, "Preview: exactly this is posted, publicly, on GitHub", x, 360, w, 20, 0)
	label(wnd, "No logs or screenshots, for your safety: only what you see below is sent.", x, 382, w, 20, 0)
	preview := ui.NewEdit(wnd, ui.OptsEdit().Position(ui.Dpi(x, 408)).Width(ui.DpiX(w)).Height(ui.DpiY(176)).
		CtrlStyle(co.ES_MULTILINE|co.ES_READONLY|co.ES_AUTOVSCROLL).
		WndStyle(co.WS_CHILD|co.WS_VISIBLE|co.WS_TABSTOP|co.WS_VSCROLL|co.WS_BORDER))
	account := label(wnd, "", x, 602, 370, 20, co.SS_ENDELLIPSIS)
	submit := okCancel(wnd, "&Submit", 394, 596)

	current := func() apps.App {
		i := appBox.SelectedIndex()
		if i < 0 || i >= len(list) {
			return apps.App{}
		}
		return list[i]
	}
	build := func() issue.Draft {
		app := current()
		d := issue.Draft{
			Owner: apps.Owner, Repo: app.Name,
			Kind:        issue.Kinds[max(0, kindBox.SelectedIndex())],
			Title:       titleEdit.Text(),
			Description: descEdit.Text(),
			Sender:      appName + " " + a.version,
		}
		if verBox.IsChecked() && app.Version != "" {
			d.AppVersion = app.Name + " " + app.Version
		}
		if winBox.IsChecked() {
			d.Windows = a.windowsV
		}
		if crashBox.IsChecked() {
			d.Crash = crashText
		}
		return d
	}
	update := func() {
		app := current()
		if app.Version == "" {
			verBox.SetCheck(false)
			setWindowText(verValue.Hwnd(), "not found on this computer")
		} else {
			setWindowText(verValue.Hwnd(), app.Name+" "+app.Version)
		}
		verBox.Hwnd().EnableWindow(app.Version != "")
		setWindowText(hintLabel.Hwnd(), hint(issue.Kinds[max(0, kindBox.SelectedIndex())]))
		setWindowText(preview.Hwnd(), crlf(build().Preview()))
		who := "When you submit, you sign in with GitHub first."
		if a.session.SignedIn() {
			who = "Posted as " + a.session.Login() + " on GitHub."
		}
		setWindowText(account.Hwnd(), who)
	}
	appBox.On().CbnSelChange(update)
	kindBox.On().CbnSelChange(update)
	titleEdit.On().EnChange(update)
	descEdit.On().EnChange(update)
	for _, b := range []*ui.CheckBox{verBox, winBox, crashBox} {
		b.On().BnClicked(update)
	}

	sent := false
	submit.On().BnClicked(func() {
		d := build()
		if p := d.Problem(); p != "" {
			a.msgBox(p, co.MB_ICONINFORMATION)
			if strings.TrimSpace(d.Title) == "" {
				titleEdit.Focus()
			} else {
				descEdit.Focus()
			}
			return
		}
		created, ok := a.post2GitHub(d)
		if !ok {
			update() // the sign-in may have changed
			return
		}
		sent = true
		a.cfg.LastApp = d.Repo
		a.saveSettings()
		if req.crash != nil {
			report.Remove(*req.crash)
			a.scanCrashes()
			a.refresh()
		}
		closeModal(wnd)
		text := fmt.Sprintf("Thank you. Your report is issue #%d of %s on GitHub.\n\nOpen it in the browser?", created.Number, d.Repo)
		if a.msgBox(text, co.MB_YESNO|co.MB_ICONINFORMATION) == co.ID_YES {
			shellOpen(a.wnd.Hwnd(), created.URL)
		}
	})

	var bold, mono uintptr
	wnd.On().WmCreate(func(_ ui.WmCreate) int {
		bold = boldFont(addHead, prevHead)
		lf := messageFont()
		face, _ := syscall.UTF16FromString("Consolas")
		copy(lf.FaceName[:], face)
		if mono = createFont(&lf); mono != 0 {
			preview.Hwnd().SendMessage(co.WM_SETFONT, win.WPARAM(mono), 1)
		}
		titleEdit.LimitText(issue.MaxTitle)
		descEdit.LimitText(issue.MaxBody)
		if req.crash != nil {
			appBox.Hwnd().EnableWindow(false) // the crash belongs to this program
			msg := strings.TrimSpace(strings.SplitN(req.crash.Message, "\n", 2)[0])
			titleEdit.SetText(clip("Crash: "+msg, 90))
		} else {
			crashBox.Hwnd().EnableWindow(false)
		}
		if restore != nil {
			titleEdit.SetText(restore.title)
			descEdit.SetText(crlf(restore.desc))
		}
		update()
		wnd.UiThread(func() {
			if titleEdit.Text() == "" {
				titleEdit.Focus()
			} else {
				descEdit.Focus()
			}
		})
		return 0
	})
	wnd.On().WmDestroy(func() {
		if sent {
			return
		}
		t, d := titleEdit.Text(), descEdit.Text()
		if req.crash != nil && strings.HasPrefix(t, "Crash: ") && strings.TrimSpace(d) == "" {
			return // nothing typed
		}
		if strings.TrimSpace(t) != "" || strings.TrimSpace(d) != "" {
			a.draft = &draft{req: req, app: current().Name, kind: issue.Kinds[max(0, kindBox.SelectedIndex())], title: t, desc: d}
		}
	})
	a.showModal(wnd)
	deleteObject(bold)
	deleteObject(mono)
}

// post2GitHub signs in when needed and creates the issue. It reports
// whether that worked; it has told the user why not.
func (a *App) post2GitHub(d issue.Draft) (github.Created, bool) {
	if a.demo {
		a.demoRefuses()
		return github.Created{}, false
	}
	for attempt := 0; attempt < 2; attempt++ {
		if !a.session.SignedIn() && !a.signIn() {
			return github.Created{}, false
		}
		restore := waitCursor()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		var created github.Created
		err := a.session.Do(ctx, func(tok string) (err error) {
			created, err = github.CreateIssue(ctx, tok, d.Owner, d.Repo, d.Build())
			slog.Info("issue", "repo", d.Repo, "err", err)
			return err
		})
		cancel()
		restore()
		switch {
		case err == nil:
			return created, true
		case errors.Is(err, github.ErrUnauthorized), errors.Is(err, token.ErrSignedOut):
			// The session has forgotten the sign-in.
			if attempt == 0 && a.msgBox("The sign-in with GitHub is no longer valid. Sign in again to send the report?",
				co.MB_OKCANCEL|co.MB_ICONINFORMATION) != co.ID_OK {
				return github.Created{}, false
			}
		default:
			a.msgBox("The report could not be sent. It is still here, so you can try again.\n\n"+err.Error(), co.MB_ICONEXCLAMATION)
			return github.Created{}, false
		}
	}
	return github.Created{}, false
}
