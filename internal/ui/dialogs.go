//go:build windows

package ui

import (
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

// The dialogs have no visible owner. They belong to the hidden window,
// which is moved to the middle of the screen first, because windigo centres
// a dialog on its owner.

// owner returns the window that a new dialog or message belongs to: the
// innermost dialog that is open, or else the hidden window.
func (a *App) owner() ui.Parent {
	if n := len(a.modals); n > 0 {
		return a.modals[n-1]
	}
	// The monitor with the mouse pointer is where the user is looking.
	pt, _ := win.GetCursorPos()
	if mi, err := win.MonitorFromPoint(pt, co.MONITOR_DEFAULTTONEAREST).GetMonitorInfo(); err == nil {
		rc := mi.RcWork
		a.wnd.Hwnd().SetWindowPos(0, win.POINT{X: (rc.Left + rc.Right) / 2, Y: (rc.Top + rc.Bottom) / 2},
			win.SIZE{}, co.SWP_NOSIZE|co.SWP_NOZORDER|co.SWP_NOACTIVATE)
	}
	return a.wnd
}

// showModal shows a dialog of newModal and waits until it is closed.
func (a *App) showModal(wnd *ui.Modal) {
	a.blocked++
	a.modals = append(a.modals, wnd)
	wnd.ShowModal()
	a.modals = a.modals[:len(a.modals)-1]
	a.blocked--
}

// msgBox shows a message box and returns the button that closed it.
func (a *App) msgBox(text string, flags co.MB) co.ID {
	a.blocked++
	defer func() { a.blocked-- }()
	ret, _ := a.owner().Hwnd().MessageBox(text, appName, flags|co.MB_SETFOREGROUND)
	return ret
}

func closeModal(wnd *ui.Modal) { wnd.Hwnd().SendMessage(co.WM_CLOSE, 0, 0) }

func label(parent ui.Parent, text string, x, y, cx, cy int, style co.SS) *ui.Static {
	return ui.NewStatic(parent, ui.OptsStatic().Text(text).Position(ui.Dpi(x, y)).Size(ui.Dpi(cx, cy)).
		CtrlStyle(co.SS_LEFT|co.SS_NOPREFIX|style))
}

func okCancel(wnd *ui.Modal, okText string, x, y int) *ui.Button {
	ok := ui.NewButton(wnd, ui.OptsButton().Text(okText).Position(ui.Dpi(x, y)).
		CtrlId(uint16(co.ID_OK)).CtrlStyle(co.BS_DEFPUSHBUTTON))
	cancel := ui.NewButton(wnd, ui.OptsButton().Text("Cancel").Position(ui.Dpi(x+96, y)).
		CtrlId(uint16(co.ID_CANCEL)))
	cancel.On().BnClicked(func() { closeModal(wnd) })
	return ok
}

// boldFont makes the font of the headings in a dialog: the message font,
// semibold. The caller deletes it when the dialog has closed.
func boldFont(headings ...*ui.Static) uintptr {
	lf := messageFont()
	lf.Weight = 600
	font := createFont(&lf)
	if font != 0 {
		for _, h := range headings {
			h.Hwnd().SendMessage(co.WM_SETFONT, win.WPARAM(font), 1)
		}
	}
	return font
}

// checkBox makes a check box with a label. In dark mode the label is a
// separate text (a themed check box draws its text black, also in dark
// mode); clicking it toggles the box.
func checkBox(parent ui.Parent, text string, x, y, cx int, checked bool) *ui.CheckBox {
	state := co.BST_UNCHECKED
	if checked {
		state = co.BST_CHECKED
	}
	if !darkMode {
		return ui.NewCheckBox(parent, ui.OptsCheckBox().Text(text).Position(ui.Dpi(x, y+2)).Size(ui.Dpi(cx, 20)).State(state))
	}
	box := ui.NewCheckBox(parent, ui.OptsCheckBox().Position(ui.Dpi(x, y+2)).Size(ui.Dpi(18, 20)).State(state))
	lbl := ui.NewStatic(parent, ui.OptsStatic().Text(text).Position(ui.Dpi(x+19, y+4)).Size(ui.Dpi(cx-19, 18)).
		CtrlStyle(co.SS_LEFT|co.SS_NOTIFY))
	lbl.On().StnClicked(func() {
		if r, _, _ := procIsWindowEnabled.Call(uintptr(box.Hwnd())); r != 0 {
			box.SetCheckAndTrigger(!box.IsChecked())
		}
	})
	return box
}
