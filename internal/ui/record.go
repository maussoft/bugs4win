//go:build windows

package ui

// Recording a problem: the dialog that starts it, the bar that stays while
// it runs, and the review before anything is kept. Then the user saves the
// recording, submits it as an issue on GitHub, or forgets it.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/maussoft/bugs4win/internal/apps"
	"github.com/maussoft/bugs4win/internal/incident"
	"github.com/maussoft/bugs4win/internal/issue"
	"github.com/maussoft/bugs4win/internal/record"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
	"github.com/rodrigocfd/windigo/x/cosh"
	"github.com/rodrigocfd/windigo/x/winsh"
	"golang.org/x/sys/windows"
)

// recordProblem goes through all of it.
func (a *App) recordProblem(name string) {
	if a.demo {
		a.demoRefuses()
		return
	}
	app, complaint, ok := a.askRecording(name)
	if !ok {
		return
	}
	restore := waitCursor()
	s, err := record.Start(app, complaint, a.version == "dev")
	restore()
	if err != nil {
		a.msgBox("Could not start the recording.\n\n"+err.Error(), co.MB_ICONEXCLAMATION)
		return
	}
	a.recordingBar(app.Name, s)
	_, ever, _ := s.Status()
	restore = waitCursor()
	if ever == 0 {
		s.Discard()
		restore()
		a.msgBox(app.Name+" could not be recorded. It may be an older version, which cannot be recorded, or run as administrator.", co.MB_ICONEXCLAMATION)
		return
	}
	r, err := s.Stop()
	restore()
	if err != nil {
		a.msgBox("Could not read the recording.\n\n"+err.Error(), co.MB_ICONEXCLAMATION)
		return
	}
	a.review(r)
	os.RemoveAll(r.Dir)
}

func (a *App) askRecording(name string) (app apps.App, complaint string, ok bool) {
	list := apps.Present(apps.Detect())
	if len(list) == 0 {
		a.msgBox("No 4win programs were found on this computer.", co.MB_ICONINFORMATION)
		return
	}
	names, sel := make([]string, len(list)), 0
	for i, p := range list {
		names[i] = p.Label()
		if p.Name == name || name == "" && p.Name == a.cfg.LastApp {
			sel = i
		}
	}
	wnd := newModal(a.owner(), ui.OptsModal().Title("Record a problem").Size(ui.Dpi(480, 356)), 0)
	const x, w = 14, 452
	label(wnd, "Program", x, 17, 80, 20, 0)
	box := ui.NewComboBox(wnd, ui.OptsComboBox().Position(ui.Dpi(100, 14)).Width(ui.DpiX(366)).
		CtrlStyle(co.CBS_DROPDOWNLIST).Texts(names...).Select(sel))
	label(wnd, "What is wrong? What did you expect?", x, 50, w, 20, 0)
	text := ui.NewEdit(wnd, ui.OptsEdit().Position(ui.Dpi(x, 72)).Width(ui.DpiX(w)).Height(ui.DpiY(80)).
		CtrlStyle(co.ES_MULTILINE|co.ES_WANTRETURN|co.ES_AUTOVSCROLL).
		WndStyle(co.WS_CHILD|co.WS_VISIBLE|co.WS_TABSTOP|co.WS_VSCROLL|co.WS_BORDER))
	head := label(wnd, "Everything in this program is recorded", x, 166, w, 20, 0)
	label(wnd, "What you click and type, the names of files, and pictures of its windows with what is in them. "+
		"What you type in password boxes is not recorded, and neither are other programs.", x, 188, w, 52, 0)
	label(wnd, "The recording stops when you stop it. Then you can look through it and remove steps, "+
		"before you save it, submit it as an issue or throw it away. Nothing is sent by itself.", x, 248, w, 52, 0)
	start := okCancel(wnd, "&Start", 274, 314)
	start.On().BnClicked(func() {
		if i := box.SelectedIndex(); i >= 0 {
			app, complaint, ok = list[i], strings.ReplaceAll(text.Text(), "\r\n", "\n"), true
		}
		closeModal(wnd)
	})
	var bold uintptr
	wnd.On().WmCreate(func(_ ui.WmCreate) int {
		bold = boldFont(head)
		wnd.UiThread(func() { text.Focus() })
		return 0
	})
	a.showModal(wnd)
	deleteObject(bold)
	if ok {
		a.cfg.LastApp = app.Name
		a.saveSettings()
	}
	return
}

// recordingBar shows that a recording is running, until the user stops it.
func (a *App) recordingBar(name string, s *record.Session) {
	wnd := newModal(a.owner(), ui.OptsModal().Title("Recording "+name).Size(ui.Dpi(330, 84)), co.WS_EX_TOPMOST)
	status := label(wnd, "Waiting for "+name+"...", 14, 12, 302, 20, co.SS_ENDELLIPSIS)
	mark := ui.NewButton(wnd, ui.OptsButton().Text("It happened &now").Position(ui.Dpi(14, 44)).Width(ui.DpiX(150)))
	stop := ui.NewButton(wnd, ui.OptsButton().Text("&Stop").Position(ui.Dpi(228, 44)).CtrlStyle(co.BS_DEFPUSHBUTTON))
	marks := 0
	const timer = 1
	update := func() {
		now, ever, events := s.Status()
		d := time.Since(s.Started()).Round(time.Second)
		text := fmt.Sprintf("%d:%02d, %d events", int(d.Minutes()), int(d.Seconds())%60, events)
		switch {
		case ever == 0 && d > 5*time.Second:
			text = name + " does not answer. Is it an older version?"
		case ever == 0:
			return
		case now == 0:
			text += ", " + name + " has ended"
		case marks > 0:
			text += fmt.Sprintf(", marked %d×", marks)
		}
		setWindowText(status.Hwnd(), text)
	}
	mark.On().BnClicked(func() {
		s.Mark()
		marks++
		update()
	})
	stop.On().BnClicked(func() { closeModal(wnd) })
	wnd.On().WmCreate(func(_ ui.WmCreate) int {
		wnd.Hwnd().SetTimer(timer, 500)
		// In the corner, where it covers the least.
		rc, err := wnd.Hwnd().GetWindowRect()
		mi, merr := wnd.Hwnd().MonitorFromWindow(co.MONITOR_DEFAULTTONEAREST).GetMonitorInfo()
		if err == nil && merr == nil {
			gap := int32(ui.DpiX(16))
			wnd.Hwnd().SetWindowPos(0, win.POINT{X: mi.RcWork.Right - (rc.Right - rc.Left) - gap, Y: mi.RcWork.Bottom - (rc.Bottom - rc.Top) - gap},
				win.SIZE{}, co.SWP_NOSIZE|co.SWP_NOZORDER|co.SWP_NOACTIVATE)
		}
		return 0
	})
	wnd.On().WmTimer(timer, update)
	a.showModal(wnd)
}

// review lets the user remove steps and save the recording.
func (a *App) review(r *incident.Recording) {
	wnd := newModal(a.owner(), ui.OptsModal().Title("Look through the recording").Size(ui.Dpi(640, 430)), 0)
	const x, w = 14, 612
	label(wnd, "Remove the steps that you do not want to share. What you did in a step can still be seen in the pictures of "+
		"later steps: a double click shows them. An issue on GitHub is public, with the zip in it.", x, 12, w, 40, 0)
	list := ui.NewListView(wnd, ui.OptsListView().Position(ui.Dpi(x, 58)).Size(ui.Dpi(w, 314)).
		CtrlStyle(co.LVS_REPORT|co.LVS_SHOWSELALWAYS|co.LVS_NOSORTHEADER).
		CtrlExStyle(co.LVS_EX_FULLROWSELECT))
	remove := ui.NewButton(wnd, ui.OptsButton().Text("&Remove step").Position(ui.Dpi(x, 388)).Width(ui.DpiX(110)))
	submit := ui.NewButton(wnd, ui.OptsButton().Text("Submit as &issue...").Position(ui.Dpi(278, 388)).Width(ui.DpiX(140)))
	save := ui.NewButton(wnd, ui.OptsButton().Text("&Save...").Position(ui.Dpi(426, 388)).Width(ui.DpiX(96)).CtrlStyle(co.BS_DEFPUSHBUTTON))
	discard := ui.NewButton(wnd, ui.OptsButton().Text("&Discard").Position(ui.Dpi(530, 388)).Width(ui.DpiX(96)))
	saved := false

	wnd.On().WmCreate(func(_ ui.WmCreate) int {
		list.AddCol("Step", ui.DpiX(48))
		list.AddCol("Time", ui.DpiX(70))
		list.AddCol("What you did", ui.DpiX(220))
		list.AddCol("What followed", ui.DpiX(250))
		for _, s := range r.Steps {
			list.AddItem(s.ID, s.Time.Format("15:04:05"), s.Did, strings.Join(s.Effects(), ", "))
		}
		return 0
	})
	show := func() {
		item, ok := list.FocusedItem()
		if !ok {
			return
		}
		for i := item.Index(); i >= 0; i-- { // the last picture until then
			if p := r.Steps[i].Picture(); p != "" {
				shellOpen(wnd.Hwnd(), filepath.Join(r.Dir, filepath.FromSlash(p)))
				return
			}
		}
	}
	list.On().NmDblClk(func(_ *win.NMITEMACTIVATE) { show() })
	remove.On().BnClicked(func() {
		for _, item := range list.SelectedItems() {
			i := item.Index()
			if err := r.Drop(r.Steps[i].ID); err != nil {
				a.msgBox("Could not remove the step.\n\n"+err.Error(), co.MB_ICONEXCLAMATION)
				return
			}
			item.SetText(2, r.Steps[i].Did)
			item.SetText(3, "")
		}
	})
	save.On().BnClicked(func() {
		path, ok := saveZipDialog(wnd.Hwnd(), r.Meta.App+" problem "+r.Meta.Started.Format("2006-01-02 1504"))
		if !ok {
			return
		}
		restore := waitCursor()
		err := r.Zip(path)
		restore()
		if err != nil {
			a.msgBox("Could not save the recording.\n\n"+err.Error(), co.MB_ICONEXCLAMATION)
			return
		}
		saved = true
		closeModal(wnd)
	})
	submit.On().BnClicked(func() {
		if a.submitRecording(wnd.Hwnd(), r) {
			saved = true
			closeModal(wnd)
		}
	})
	discard.On().BnClicked(func() { closeModal(wnd) })
	wnd.On().WmClose(func() {
		if saved || a.msgBox("Throw the recording away? It is not saved.", co.MB_OKCANCEL|co.MB_ICONQUESTION) == co.ID_OK {
			endModal(wnd)
		}
	})
	a.showModal(wnd)
}

// submitRecording puts the zip in the Downloads folder and opens the page of
// GitHub for a new issue, where the user adds it and submits. Nothing is sent
// before that.
func (a *App) submitRecording(owner win.HWND, r *incident.Recording) bool {
	pictures, typed := r.Contents()
	warning := fmt.Sprintf("Privacy warning: the recording becomes public.\n\n"+
		"Everybody on the internet can download it, without signing in, and copies stay around when you delete it. It has:\n\n"+
		"- pictures of the windows of %s: %d\n"+
		"- texts that you typed: %d\n"+
		"- names of files and folders, which often have your user name\n"+
		"- your version of Windows and the times at which you did things\n\n"+
		"Look at the pictures first: they show documents, names and whatever else was open in %s. "+
		"If anything in them is private, press Cancel and remove the steps, or save the recording and send it to the makers in another way.\n\n"+
		"Press OK to open a new issue in your browser. Drag the zip file, which is shown in its folder, into the text. "+
		"GitHub gets the file as soon as you drop it, also when you do not create the issue.",
		r.Meta.App, pictures, typed, r.Meta.App)
	if a.msgBox(warning, co.MB_OKCANCEL|co.MB_ICONEXCLAMATION|co.MB_DEFBUTTON2) != co.ID_OK {
		return false
	}
	dir, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, 0)
	if err != nil {
		a.msgBox("Could not find the Downloads folder.\n\n"+err.Error(), co.MB_ICONEXCLAMATION)
		return false
	}
	path := filepath.Join(dir, r.Meta.App+" recording "+r.Meta.Started.Format("2006-01-02 150405")+".zip")
	restore := waitCursor()
	err = r.Attachment(path)
	restore()
	if errors.Is(err, incident.ErrTooLarge) {
		a.msgBox("The recording is larger than the 25 MB that GitHub takes. Remove steps, or save it and send it in another way.", co.MB_ICONEXCLAMATION)
		return false
	}
	if err != nil {
		a.msgBox("Could not save the recording.\n\n"+err.Error(), co.MB_ICONEXCLAMATION)
		return false
	}
	title, _, _ := strings.Cut(strings.TrimSpace(r.Meta.Complaint), "\n")
	if title == "" {
		title = "Problem with " + r.Meta.App
	}
	d := issue.Draft{Owner: apps.Owner, Repo: r.Meta.App, Kind: issue.Bug, Title: clip(title, 90),
		Description: r.Meta.Complaint, AppVersion: r.Meta.App + " " + r.Version(), Windows: r.Meta.Windows}
	shellOpen(owner, d.FormURL())
	showInFolder(path)
	return true
}

// showInFolder opens the folder of a file with the file selected.
func showInFolder(path string) {
	cmd := exec.Command("explorer.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	if cmd.Start() == nil {
		cmd.Process.Release()
	}
}

// endModal closes a dialog that answers WM_CLOSE itself.
func endModal(wnd *ui.Modal) {
	if owner, err := wnd.Hwnd().GetWindow(co.GW_OWNER); err == nil {
		owner.EnableWindow(true)
	}
	wnd.Hwnd().DestroyWindow()
}

func saveZipDialog(owner win.HWND, name string) (string, bool) {
	rel := win.NewOleReleaser()
	defer rel.Release()
	var dlg *winsh.IFileSaveDialog
	if err := win.CoCreateInstance(rel, &cosh.CLSID_FileSaveDialog, nil, co.CLSCTX_INPROC_SERVER, &dlg); err != nil {
		return "", false
	}
	opts, _ := dlg.GetOptions()
	dlg.SetOptions(opts | cosh.FOS_FORCEFILESYSTEM | cosh.FOS_OVERWRITEPROMPT)
	dlg.SetFileTypes([]winsh.COMDLG_FILTERSPEC{{Name: "Zip files (*.zip)", Spec: "*.zip"}})
	dlg.SetDefaultExtension("zip")
	dlg.SetFileName(name)
	if ok, _ := dlg.Show(owner); !ok {
		return "", false
	}
	item, err := dlg.GetResult(rel)
	if err != nil {
		return "", false
	}
	path, err := item.GetDisplayName(cosh.SIGDN_FILESYSPATH)
	return path, err == nil && path != ""
}
