//go:build !windows

package token

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/maussoft/bugs4win/internal/github"
)

func newTestSession(t *testing.T, now *time.Time, refresh func(string) (github.Token, error)) *Session {
	protect = func(b []byte) ([]byte, error) { return bytes.Clone(b), nil }
	unprotect = func(b []byte) ([]byte, error) { return bytes.Clone(b), nil }
	s := NewSession(t.TempDir())
	s.now = func() time.Time { return *now }
	s.refresh = func(_ context.Context, r string) (github.Token, error) { return refresh(r) }
	return s
}

func TestSessionRefreshesBeforeExpiry(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	var calls int
	s := newTestSession(t, &now, func(r string) (github.Token, error) {
		calls++
		if r != "ref1" {
			return github.Token{}, github.ErrUnauthorized
		}
		return github.Token{Access: "tok2", Refresh: "ref2", Expiry: now.Add(8 * time.Hour), RefreshExpiry: now.Add(4000 * time.Hour)}, nil
	})
	if err := s.Do(context.Background(), func(string) error { return nil }); !errors.Is(err, ErrSignedOut) {
		t.Fatalf("signed out: %v", err)
	}
	s.Set(github.Token{Access: "tok1", Refresh: "ref1", Expiry: now.Add(8 * time.Hour), RefreshExpiry: now.Add(4000 * time.Hour)}, "octo")

	var used []string
	use := func(tok string) error { used = append(used, tok); return nil }
	s.Do(context.Background(), use)
	now = now.Add(8*time.Hour - time.Minute) // almost expired
	s.Do(context.Background(), use)
	s.Do(context.Background(), use)
	if want := []string{"tok1", "tok2", "tok2"}; len(used) != 3 || used[0] != want[0] || used[1] != want[1] || used[2] != want[2] {
		t.Fatalf("used %v, want %v", used, want)
	}
	if calls != 1 {
		t.Errorf("%d refreshes, want 1", calls)
	}
	// The new tokens were saved, the used refresh token is gone.
	if got := NewSession(s.dir); got.s.Token != "tok2" || got.s.Refresh != "ref2" || got.Login() != "octo" {
		t.Errorf("saved %+v", got.s)
	}
}

func TestSessionRetriesOnceWhenRejected(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	s := newTestSession(t, &now, func(r string) (github.Token, error) {
		return github.Token{Access: "tok2", Refresh: "ref2"}, nil
	})
	s.Set(github.Token{Access: "tok1", Refresh: "ref1"}, "octo")
	var used []string
	err := s.Do(context.Background(), func(tok string) error {
		used = append(used, tok)
		if tok == "tok1" {
			return github.ErrUnauthorized
		}
		return nil
	})
	if err != nil || len(used) != 2 || used[1] != "tok2" {
		t.Fatalf("Do = %v, used %v", err, used)
	}
}

func TestSessionForgetsWhenRefreshFails(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	s := newTestSession(t, &now, func(string) (github.Token, error) { return github.Token{}, github.ErrUnauthorized })
	s.Set(github.Token{Access: "tok1", Refresh: "ref1", Expiry: now.Add(time.Minute)}, "octo")
	err := s.Do(context.Background(), func(string) error { t.Error("called with a stale token"); return nil })
	if !errors.Is(err, github.ErrUnauthorized) || s.SignedIn() {
		t.Fatalf("Do = %v, signed in %v", err, s.SignedIn())
	}
	if _, ok := Load(s.dir); ok {
		t.Error("the file was kept")
	}
}

func TestSessionKeepsSignInOnNetworkError(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	s := newTestSession(t, &now, func(string) (github.Token, error) { return github.Token{}, errors.New("offline") })
	s.Set(github.Token{Access: "tok1", Refresh: "ref1", Expiry: now.Add(time.Minute)}, "octo")
	if err := s.Do(context.Background(), func(string) error { return nil }); err == nil || !s.SignedIn() {
		t.Fatalf("Do = %v, signed in %v", err, s.SignedIn())
	}
}

func TestSessionWithoutExpiry(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	s := newTestSession(t, &now, func(string) (github.Token, error) { t.Error("refreshed"); return github.Token{}, nil })
	s.Set(github.Token{Access: "tok"}, "octo")
	now = now.Add(10000 * time.Hour)
	if err := s.Do(context.Background(), func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	// Rejected without a refresh token: sign in again.
	if err := s.Do(context.Background(), func(string) error { return github.ErrUnauthorized }); !errors.Is(err, github.ErrUnauthorized) || s.SignedIn() {
		t.Fatalf("Do = %v, signed in %v", err, s.SignedIn())
	}
}

func TestSessionOneRefreshAtATime(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	calls := 0
	s := newTestSession(t, &now, func(r string) (github.Token, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		time.Sleep(10 * time.Millisecond)
		if r != "ref1" {
			return github.Token{}, github.ErrUnauthorized // a used refresh token
		}
		return github.Token{Access: "tok2", Refresh: "ref2", Expiry: now.Add(8 * time.Hour)}, nil
	})
	s.Set(github.Token{Access: "tok1", Refresh: "ref1", Expiry: now.Add(time.Minute)}, "octo")
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if err := s.Do(context.Background(), func(string) error { return nil }); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if calls != 1 || !s.SignedIn() {
		t.Errorf("%d refreshes, signed in %v", calls, s.SignedIn())
	}
}
