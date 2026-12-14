package issue

import (
	"net/url"
	"strings"
	"testing"
)

func TestFormURL(t *testing.T) {
	d := Draft{Owner: "maussoft", Repo: "note4win", Title: "Find & replace fails", Description: "100% of the time\r\n#1", AppVersion: "note4win 0.1.15", Windows: "Windows 11"}
	u, err := url.Parse(d.FormURL())
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Host != "github.com" || u.Path != "/maussoft/note4win/issues/new" || q.Get("title") != d.Title {
		t.Errorf("url: %s", u)
	}
	for _, want := range []string{"100% of the time\n#1\n\n**Recording:**", "**Version:** note4win 0.1.15", "**Windows:** Windows 11"} {
		if !strings.Contains(q.Get("body"), want) {
			t.Errorf("no %q in %q", want, q.Get("body"))
		}
	}
}

func TestFormURLIsCut(t *testing.T) {
	d := Draft{Owner: "maussoft", Repo: "note4win", Title: strings.Repeat("é", 400), Description: strings.Repeat("één regel\n", 2000)}
	s := d.FormURL()
	u, err := url.Parse(s)
	if err != nil || len(s) > maxURL {
		t.Fatalf("%d bytes, %v", len(s), err)
	}
	if b := u.Query().Get("body"); !strings.Contains(b, "the rest is in summary.md") || !strings.Contains(b, "**Recording:**") || strings.Contains(b, "�") {
		t.Errorf("body: %q", b)
	}
}
