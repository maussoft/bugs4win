package replies

import (
	"context"
	"testing"
	"time"

	"github.com/maussoft/bugs4win/internal/github"
)

type fake struct {
	issues   []github.Issue
	comments map[int][]github.Comment
	calls    int
}

func (f *fake) MyIssues(context.Context) ([]github.Issue, error) { return f.issues, nil }

func (f *fake) Comments(_ context.Context, _ string, n int, since time.Time) ([]github.Comment, error) {
	f.calls++
	var out []github.Comment
	for _, c := range f.comments[n] {
		if c.CreatedAt.After(since) {
			out = append(out, c)
		}
	}
	return out, nil
}

func at(h int) time.Time { return time.Date(2026, 12, 6, h, 0, 0, 0, time.UTC) }

func TestCheck(t *testing.T) {
	dir := t.TempDir()
	tr := Load(dir)
	f := &fake{
		issues: []github.Issue{
			{Repo: "note4win", Number: 1, Title: "Old", CreatedAt: at(1), UpdatedAt: at(2), Comments: 1},
			{Repo: "calc4win", Number: 7, Title: "New", CreatedAt: at(11), UpdatedAt: at(11)},
		},
		comments: map[int][]github.Comment{1: {{Login: "dev", CreatedAt: at(2)}}},
	}
	// First check at 10: the old reply is from before, not new.
	fresh, err := tr.Check(context.Background(), "me", f, at(10))
	if err != nil || len(fresh) != 0 || tr.Total() != 0 {
		t.Fatalf("first check: %v %v total %d", fresh, err, tr.Total())
	}

	// Replies come in: one by the maker, one by me, one by a bot.
	f.issues[1].UpdatedAt, f.issues[1].Comments = at(13), 3
	f.comments[7] = []github.Comment{
		{Login: "dev", URL: "u1", CreatedAt: at(12)},
		{Login: "Me", CreatedAt: at(12)},
		{Login: "ci[bot]", CreatedAt: at(13)},
	}
	fresh, _ = tr.Check(context.Background(), "me", f, at(14))
	if len(fresh) != 1 || fresh[0].New != 1 || tr.Total() != 1 {
		t.Fatalf("fresh = %+v, total %d", fresh, tr.Total())
	}
	if u := tr.Unread(); u[0].URL != "u1" || u[0].Label() != "calc4win #7: New" {
		t.Errorf("unread = %+v", u)
	}

	// Nothing changed: no new calls, nothing fresh.
	calls := f.calls
	if fresh, _ = tr.Check(context.Background(), "me", f, at(15)); len(fresh) != 0 || f.calls != calls {
		t.Errorf("unchanged check: fresh %v, %d calls", fresh, f.calls-calls)
	}

	// Kept on disk.
	if Load(dir).Total() != 1 {
		t.Error("not saved")
	}

	tr.MarkRead("calc4win", 7, at(16))
	if tr.Total() != 0 {
		t.Error("MarkRead")
	}
	f.issues[1].UpdatedAt = at(18)
	f.comments[7] = append(f.comments[7], github.Comment{Login: "dev", CreatedAt: at(17)})
	tr.Check(context.Background(), "me", f, at(19))
	if tr.Total() != 1 {
		t.Errorf("after read and a new reply: total %d, want 1", tr.Total())
	}
	tr.MarkAllRead(at(20))
	if tr.Total() != 0 {
		t.Error("MarkAllRead")
	}

	// Another account starts over.
	tr.Check(context.Background(), "other", f, at(21))
	if tr.Total() != 0 {
		t.Error("other account")
	}
	if err := tr.Forget(); err != nil || Load(dir).Total() != 0 {
		t.Errorf("Forget: %v", err)
	}
}
