package issue

import (
	"strings"
	"testing"
	"time"
)

func TestBuildIncludesOnlyWhatIsTicked(t *testing.T) {
	d := Draft{Owner: "maussoft", Repo: "note4win", Kind: Feature,
		Title: "  Dark\nmode  ", Description: "Please add it.\r\n", Sender: "bugs4win 0.1.0"}
	iss := d.Build()
	if iss.Title != "Dark mode" {
		t.Errorf("title = %q", iss.Title)
	}
	if len(iss.Labels) != 1 || iss.Labels[0] != "enhancement" {
		t.Errorf("labels = %v", iss.Labels)
	}
	for _, s := range []string{"Version", "Windows", "Crash"} {
		if strings.Contains(iss.Body, s) {
			t.Errorf("body has %s, which was not ticked:\n%s", s, iss.Body)
		}
	}
	if !strings.HasPrefix(iss.Body, "Please add it.\n") || strings.Contains(iss.Body, "\r") {
		t.Errorf("body = %q", iss.Body)
	}

	d.AppVersion, d.Windows, d.Crash = "note4win 0.1.12", "Windows 11", "panic: x\n```\ny"
	iss = d.Build()
	for _, s := range []string{"**Version:** note4win 0.1.12", "**Windows:** Windows 11", "````\npanic: x\n```\ny\n````"} {
		if !strings.Contains(iss.Body, s) {
			t.Errorf("body lacks %q:\n%s", s, iss.Body)
		}
	}
}

func TestPreviewShowsBody(t *testing.T) {
	d := Draft{Owner: "maussoft", Repo: "calc4win", Kind: Other, Title: "Hi", Description: "Nice"}
	p := d.Preview()
	if !strings.Contains(p, "github.com/maussoft/calc4win") || !strings.Contains(p, d.Build().Body) {
		t.Errorf("preview:\n%s", p)
	}
	if strings.Contains(p, "Label:") {
		t.Error("Other has no label")
	}
}

func TestProblem(t *testing.T) {
	ok := Draft{Title: "t", Description: "d"}
	if p := ok.Problem(); p != "" {
		t.Errorf("Problem = %q", p)
	}
	for _, d := range []Draft{
		{Description: "d"},
		{Title: "t"},
		{Title: strings.Repeat("x", MaxTitle+1), Description: "d"},
		{Title: "t", Description: strings.Repeat("x", MaxBody)},
	} {
		if d.Problem() == "" {
			t.Errorf("no problem with %.40q / %.40q", d.Title, d.Description)
		}
	}
}

func TestScrub(t *testing.T) {
	in := `C:\Users\Maurits\go\x.go:12 c:/users/maurits/y.go "C:\\Users\\Maurits\\z" maurits@DESKTOP-1 mauritsx`
	got := Scrub(in, `C:\Users\Maurits\`, "maurits", "DESKTOP-1")
	want := `%USERPROFILE%\go\x.go:12 %USERPROFILE%/y.go "%USERPROFILE%\\z" <user>@<computer> mauritsx`
	if got != want {
		t.Errorf("Scrub =\n%s\nwant\n%s", got, want)
	}
	if got := Scrub("a b", "", "", ""); got != "a b" {
		t.Errorf("Scrub with nothing = %q", got)
	}
}

func TestCrashText(t *testing.T) {
	got := CrashText(" boom ", "goroutine 1\n", "0.1.0", "amd64", time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	want := "panic: boom\nversion: 0.1.0, amd64, 2026-01-02T03:04:05Z\n\ngoroutine 1"
	if got != want {
		t.Errorf("CrashText = %q", got)
	}
}
