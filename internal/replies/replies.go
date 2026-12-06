// Package replies keeps track of new replies on the user's issues: comments
// by someone else, made after the user last looked. It remembers per issue
// when the user looked, in %APPDATA%\bugs4win\replies.json.
//
// When bugs4win first sees a GitHub account, only replies from then on
// count, so signing in does not mark years of old comments as new.
package replies

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/maussoft/bugs4win/internal/github"
)

// Thread is an issue with new replies.
type Thread struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"` // of the newest reply, or else of the issue
	New    int    `json:"new"` // replies since the user looked
	// Seen is when the user last looked; Checked is the update time of the
	// issue that New was counted at.
	Seen    time.Time `json:"seen"`
	Checked time.Time `json:"checked"`
	Latest  time.Time `json:"latest,omitempty"` // of the newest reply
}

// Label is how a thread is shown in the menu.
func (t Thread) Label() string {
	return t.Repo + " #" + strconv.Itoa(t.Number) + ": " + t.Title
}

func key(repo string, number int) string { return repo + "#" + strconv.Itoa(number) }

// Tracker is the state; it is safe for use by several goroutines.
type Tracker struct {
	mu   sync.Mutex
	path string
	s    state
}

type state struct {
	Login    string             `json:"login"`
	Baseline time.Time          `json:"baseline"`
	Threads  map[string]*Thread `json:"threads"`
}

// Load reads the state from dir.
func Load(dir string) *Tracker {
	t := &Tracker{path: filepath.Join(dir, "replies.json")}
	if data, err := os.ReadFile(t.path); err == nil {
		json.Unmarshal(data, &t.s)
	}
	if t.s.Threads == nil {
		t.s.Threads = map[string]*Thread{}
	}
	return t
}

func (t *Tracker) save() error {
	if t.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(t.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(t.s, "", "  ")
	if err != nil {
		return err
	}
	tmp := t.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, t.path)
}

// Source is where Check gets the issues and comments: GitHub, or a fake in
// the tests.
type Source interface {
	MyIssues(ctx context.Context) ([]github.Issue, error)
	Comments(ctx context.Context, repo string, number int, since time.Time) ([]github.Comment, error)
}

// Check asks the source for the issues of login and counts the new replies.
// It returns the threads that got more new replies than before.
func (t *Tracker) Check(ctx context.Context, login string, src Source, now time.Time) ([]Thread, error) {
	issues, err := src.MyIssues(ctx)
	if err != nil {
		return nil, err
	}
	type job struct {
		issue github.Issue
		since time.Time
	}
	var jobs []job
	t.mu.Lock()
	if !strings.EqualFold(t.s.Login, login) {
		t.s = state{Login: login, Baseline: now, Threads: map[string]*Thread{}}
	}
	for _, is := range issues {
		th := t.s.Threads[key(is.Repo, is.Number)]
		if th == nil {
			th = &Thread{Repo: is.Repo, Number: is.Number, Seen: maxTime(t.s.Baseline, is.CreatedAt)}
			t.s.Threads[key(is.Repo, is.Number)] = th
		}
		th.Title = is.Title
		if th.URL == "" {
			th.URL = is.URL
		}
		if !is.UpdatedAt.Equal(th.Checked) && is.Comments > 0 {
			jobs = append(jobs, job{is, th.Seen})
		} else if !is.UpdatedAt.Equal(th.Checked) {
			th.Checked = is.UpdatedAt
		}
	}
	t.mu.Unlock()

	var fresh []Thread
	for _, j := range jobs {
		comments, err := src.Comments(ctx, j.issue.Repo, j.issue.Number, j.since)
		if err != nil {
			return fresh, err
		}
		n, latest, url := 0, time.Time{}, ""
		for _, c := range comments {
			if strings.EqualFold(c.Login, login) || strings.HasSuffix(c.Login, "[bot]") {
				continue
			}
			n++
			if c.CreatedAt.After(latest) {
				latest, url = c.CreatedAt, c.URL
			}
		}
		t.mu.Lock()
		th := t.s.Threads[key(j.issue.Repo, j.issue.Number)]
		if th != nil && th.Seen.Equal(j.since) { // not marked read meanwhile
			if n > th.New {
				fresh = append(fresh, *th)
				fresh[len(fresh)-1].New = n
			}
			th.New = n
			th.Checked = j.issue.UpdatedAt
			if url != "" {
				th.URL, th.Latest = url, latest
			}
		}
		t.mu.Unlock()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return fresh, t.save()
}

// Unread returns the threads with new replies, the newest reply first.
func (t *Tracker) Unread() []Thread {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []Thread
	for _, th := range t.s.Threads {
		if th.New > 0 {
			out = append(out, *th)
		}
	}
	slices.SortFunc(out, func(a, b Thread) int {
		if c := b.Latest.Compare(a.Latest); c != 0 {
			return c
		}
		return cmp.Compare(a.Label(), b.Label())
	})
	return out
}

// Total is the number of new replies.
func (t *Tracker) Total() int {
	n := 0
	for _, th := range t.Unread() {
		n += th.New
	}
	return n
}

// MarkRead marks the replies of one issue as seen.
func (t *Tracker) MarkRead(repo string, number int, now time.Time) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if th := t.s.Threads[key(repo, number)]; th != nil {
		th.Seen, th.New = now, 0
		th.URL = ""
	}
	return t.save()
}

// MarkAllRead marks every reply as seen.
func (t *Tracker) MarkAllRead(now time.Time) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, th := range t.s.Threads {
		if th.New > 0 {
			th.Seen, th.New, th.URL = now, 0, ""
		}
	}
	return t.save()
}

// Forget clears everything, for a sign-out.
func (t *Tracker) Forget() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.s = state{Threads: map[string]*Thread{}}
	err := os.Remove(t.path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// Doer runs a request with a valid token: token.Session.
type Doer interface {
	Do(ctx context.Context, fn func(token string) error) error
}

// GitHub is the Source for a signed-in user.
type GitHub struct {
	Session      Doer
	Login, Owner string
}

func (g GitHub) MyIssues(ctx context.Context) (issues []github.Issue, err error) {
	err = g.Session.Do(ctx, func(tok string) error {
		issues, err = github.MyIssues(ctx, tok, g.Login, g.Owner)
		return err
	})
	return issues, err
}

func (g GitHub) Comments(ctx context.Context, repo string, number int, since time.Time) (cs []github.Comment, err error) {
	err = g.Session.Do(ctx, func(tok string) error {
		cs, err = github.Comments(ctx, tok, g.Owner, repo, number, since)
		return err
	})
	return cs, err
}
