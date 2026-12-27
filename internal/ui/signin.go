//go:build windows

package ui

// Sign in with GitHub, with the device flow: bugs4win shows a code, the
// user enters it on github.com and approves, and bugs4win receives a token
// that it keeps encrypted for the Windows user.

import (
	"context"
	"errors"
	"time"

	"github.com/maussoft/bugs4win/internal/github"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

// signIn signs the user in. It reports whether that worked.
func (a *App) signIn() bool {
	if a.demo {
		a.demoRefuses()
		return false
	}
	restore := waitCursor()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	dev, err := github.StartDevice(ctx)
	cancel()
	restore()
	if err != nil {
		text := "Could not reach GitHub to sign in.\n\n" + err.Error()
		if errors.Is(err, github.ErrNoClientID) {
			text = "This build of " + appName + " cannot sign in to GitHub: it was built without the client ID of the GitHub App."
		}
		a.msgBox(text, co.MB_ICONEXCLAMATION)
		return false
	}

	wnd := newModal(a.owner(), ui.OptsModal().Title("Sign in with GitHub").Size(ui.Dpi(460, 268)), 0)
	const x, w = 14, 432
	head := label(wnd, "Sign in with GitHub to send reports", x, 14, w, 20, 0)
	label(wnd, "Your reports are posted as GitHub issues under your GitHub name. "+
		"To sign in, enter this code on GitHub and approve "+appName+":", x, 42, w, 40, 0)
	code := label(wnd, dev.UserCode, x, 88, w, 40, co.SS_CENTER)
	open := ui.NewButton(wnd, ui.OptsButton().Text("&Copy the code and open GitHub").
		Position(ui.Dpi(x+96, 138)).Width(ui.DpiX(240)).CtrlId(uint16(co.ID_OK)).CtrlStyle(co.BS_DEFPUSHBUTTON))
	status := label(wnd, "Waiting for your approval on GitHub...", x, 178, w, 20, 0)
	label(wnd, appName+" can only create issues. It posts nothing until you press Submit.", x, 202, w, 20, 0)
	cancelBtn := ui.NewButton(wnd, ui.OptsButton().Text("Cancel").Position(ui.Dpi(358, 230)).CtrlId(uint16(co.ID_CANCEL)))
	cancelBtn.On().BnClicked(func() { closeModal(wnd) })

	open.On().BnClicked(func() {
		copyText(wnd.Hwnd(), dev.UserCode)
		shellOpen(wnd.Hwnd(), dev.VerificationURI)
		setWindowText(status.Hwnd(), "The code is on the clipboard. Waiting for your approval on GitHub...")
	})

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	closed := false
	var result github.Token
	var resultLogin string
	var failure error
	go func() {
		tok, err := github.Wait(ctx, dev)
		login := ""
		if err == nil {
			uctx, ucancel := context.WithTimeout(ctx, 30*time.Second)
			login, err = github.User(uctx, tok.Access)
			ucancel()
		}
		a.post(func() {
			if closed {
				return
			}
			if err == nil {
				result, resultLogin = tok, login
			} else {
				failure = err
			}
			closeModal(wnd)
		})
	}()

	var big, bold uintptr
	wnd.On().WmCreate(func(_ ui.WmCreate) int {
		bold = boldFont(head)
		lf := messageFont()
		lf.Height *= 2
		lf.Weight = 600
		big = createFont(&lf)
		code.Hwnd().SendMessage(co.WM_SETFONT, win.WPARAM(big), 1)
		wnd.UiThread(func() { open.Focus() })
		return 0
	})
	wnd.On().WmDestroy(func() { closed = true })
	a.showModal(wnd)
	closed = true
	stop()
	deleteObject(big)
	deleteObject(bold)

	switch {
	case result.Access != "":
		err := a.session.Set(result, resultLogin)
		a.checkRepliesSoon()
		a.refresh()
		if err != nil {
			a.msgBox("Signed in, but the sign-in could not be saved: you will be asked again next time.\n\n"+err.Error(), co.MB_ICONEXCLAMATION)
		}
		return true
	case failure != nil && !errors.Is(failure, context.Canceled):
		a.msgBox("The sign-in with GitHub did not work.\n\n"+failure.Error(), co.MB_ICONEXCLAMATION)
	}
	return false
}
