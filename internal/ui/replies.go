//go:build windows

package ui

// New replies on the user's issues. While the user is signed in, bugs4win
// asks GitHub every hour for the issues the user opened in the
// series and counts the comments by others since the user last looked. The
// count shows as an orange dot on the tray icon, in the tooltip, and in the
// menu as "My reports on GitHub (3)". These requests only read; nothing is
// posted.

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/maussoft/bugs4win/internal/apps"
	"github.com/maussoft/bugs4win/internal/github"
	"github.com/maussoft/bugs4win/internal/replies"
	"github.com/maussoft/bugs4win/internal/token"
	"github.com/rodrigocfd/windigo/win"
)

// checkReplies asks GitHub for new replies, in the background.
func (a *App) checkReplies() {
	if a.signin.Token == "" || a.polling {
		return
	}
	a.polling = true
	signin := a.signin
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		src := replies.GitHub{Token: signin.Token, Login: signin.Login, Owner: apps.Owner}
		fresh, err := a.replies.Check(ctx, signin.Login, src, time.Now())
		a.post(func() { a.repliesChecked(signin, fresh, err) })
	}()
}

func (a *App) repliesChecked(signin token.SignIn, fresh []replies.Thread, err error) {
	a.polling = false
	switch {
	case a.signin.Token != signin.Token:
		// Signed out (or in again) meanwhile: what was found is not current.
		if a.signin.Token == "" {
			a.replies.Forget()
		}
	case errors.Is(err, github.ErrUnauthorized):
		// The sign-in was revoked on GitHub or expired: forget it, so the
		// menu offers to sign in again.
		token.Delete(a.cfgDir)
		a.signin = token.SignIn{}
	case len(fresh) == 1:
		th := fresh[0]
		a.balloonCrash, a.balloonReply = "", &th
		title := "New reply on " + th.Repo + " #" + strconv.Itoa(th.Number)
		if th.New > 1 {
			title = fmt.Sprintf("%d new replies on %s #%d", th.New, th.Repo, th.Number)
		}
		a.tray.balloon(title, th.Title+"\nClick here to read it on GitHub.")
	case len(fresh) > 1:
		a.balloonCrash, a.balloonReply = "", nil
		var lines []string
		for _, th := range fresh {
			lines = append(lines, th.Label())
		}
		a.tray.balloon("New replies on your reports", strings.Join(lines, "\n"))
	}
	a.refresh()
}

// checkRepliesSoon looks for replies in a moment, after a sign-in.
func (a *App) checkRepliesSoon() {
	if h := win.HWND(a.hwnd.Load()); h != 0 {
		h.SetTimer(timerSoon, repliesSoon)
	}
}

// threads are the issues with new replies; none when signed out.
func (a *App) threads() []replies.Thread {
	if a.signin.Token == "" {
		return nil
	}
	return a.replies.Unread()
}

// replyCount is the number of new replies; 0 when signed out.
func (a *App) replyCount() int {
	n := 0
	for _, th := range a.threads() {
		n += th.New
	}
	return n
}

// withCount adds "(n)" to a text when n is not 0.
func withCount(text string, n int) string {
	if n == 0 {
		return text
	}
	return text + " (" + strconv.Itoa(n) + ")"
}

// replyMenu adds "My reports on GitHub" to the menu: a submenu with the
// issues that have new replies when signed in, else a link.
func (a *App) replyMenu(menu win.HMENU, threads []replies.Thread) {
	if a.signin.Token == "" {
		appendMenu(menu, mfString, uintptr(cmdMyReports), "&My reports on GitHub")
		return
	}
	sub, _ := win.CreatePopupMenu()
	total := 0
	for i, th := range threads {
		total += th.New
		appendMenu(sub, mfString, uintptr(cmdReply)+uintptr(i), menuText(withCount(clip(th.Label(), 64), th.New)))
	}
	if len(threads) == 0 {
		appendMenu(sub, mfString|mfGrayed, 0, "No new replies")
	}
	appendMenu(sub, mfSeparator, 0, "")
	appendMenu(sub, mfString, uintptr(cmdMyReports), "&Open all my reports")
	readAll := uintptr(mfString)
	if len(threads) == 0 {
		readAll |= mfGrayed
	}
	appendMenu(sub, readAll, uintptr(cmdReadAll), "Mark all as &read")
	appendMenu(menu, mfPopup, uintptr(sub), withCount("&My reports on GitHub", total))
}

// openThread opens an issue at its newest reply and marks it as read.
func (a *App) openThread(th replies.Thread) {
	url := th.URL
	if url == "" {
		url = "https://github.com/" + apps.Owner + "/" + th.Repo + "/issues/" + strconv.Itoa(th.Number)
	}
	shellOpen(a.wnd.Hwnd(), url)
	a.replies.MarkRead(th.Repo, th.Number, time.Now())
	if a.balloonReply != nil && a.balloonReply.Repo == th.Repo && a.balloonReply.Number == th.Number {
		a.balloonReply = nil
	}
	a.refresh()
}
