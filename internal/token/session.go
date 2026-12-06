package token

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/maussoft/bugs4win/internal/github"
)

// ErrSignedOut means there is no sign-in.
var ErrSignedOut = errors.New("not signed in to GitHub")

// refreshEarly refreshes a token this long before it expires, so that a
// request does not start with a token that runs out on the way.
const refreshEarly = 5 * time.Minute

// Session is the sign-in in use, shared by the window and the background
// check for replies. A refresh token can be used once, so one refresh runs
// at a time (refreshing) and the new tokens are saved at once. The state
// itself (mu) is only locked briefly, so the window never waits for the
// network.
type Session struct {
	refreshing sync.Mutex
	mu         sync.Mutex
	dir        string
	s          SignIn

	// For the tests.
	now     func() time.Time
	refresh func(ctx context.Context, refresh string) (github.Token, error)
}

// NewSession loads the stored sign-in from dir.
func NewSession(dir string) *Session {
	s := &Session{dir: dir, now: time.Now, refresh: github.Refresh}
	s.s, _ = Load(dir)
	return s
}

// SignedIn reports whether there is a sign-in.
func (s *Session) SignedIn() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.s.Token != ""
}

// Login is the GitHub name of the user, or "".
func (s *Session) Login() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.s.Login
}

// Set stores a new sign-in.
func (s *Session) Set(t github.Token, login string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.s = SignIn{Token: t.Access, Login: login, Refresh: t.Refresh, Expiry: t.Expiry, RefreshExpiry: t.RefreshExpiry}
	return Save(s.dir, s.s)
}

// SignOut forgets the sign-in.
func (s *Session) SignOut() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.s = SignIn{}
	return Delete(s.dir)
}

// Do calls fn with a valid token. A token that expires soon is refreshed
// first, and when GitHub rejects the token, it is refreshed and fn is tried
// once more. When that cannot be done the sign-in is forgotten and Do
// returns github.ErrUnauthorized: sign in again.
func (s *Session) Do(ctx context.Context, fn func(token string) error) error {
	tok, err := s.token(ctx, "")
	if err != nil {
		return err
	}
	err = fn(tok)
	if !errors.Is(err, github.ErrUnauthorized) {
		return err
	}
	if tok, err = s.token(ctx, tok); err != nil {
		return err
	}
	return fn(tok)
}

// token returns a token that is valid for a while. Rejected is a token that
// GitHub did not accept, which must not be returned again.
func (s *Session) token(ctx context.Context, rejected string) (string, error) {
	if tok, ok, err := s.current(rejected); ok || err != nil {
		return tok, err
	}
	s.refreshing.Lock()
	defer s.refreshing.Unlock()
	// Another caller may have refreshed while this one waited.
	if tok, ok, err := s.current(rejected); ok || err != nil {
		return tok, err
	}
	s.mu.Lock()
	cur := s.s
	s.mu.Unlock()
	if cur.Refresh == "" || (!cur.RefreshExpiry.IsZero() && s.now().After(cur.RefreshExpiry)) {
		s.forget(cur.Token)
		return "", github.ErrUnauthorized
	}
	t, err := s.refresh(ctx, cur.Refresh)
	if errors.Is(err, github.ErrUnauthorized) {
		s.forget(cur.Token)
		return "", err
	}
	if err != nil {
		return "", err // a network problem: keep the sign-in, try later
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.s.Token != cur.Token {
		return "", ErrSignedOut // signed out (or in again) meanwhile
	}
	s.s.Token, s.s.Refresh = t.Access, t.Refresh
	s.s.Expiry, s.s.RefreshExpiry = t.Expiry, t.RefreshExpiry
	if t.Refresh == "" {
		s.s.RefreshExpiry = time.Time{}
	}
	Save(s.dir, s.s) // the old refresh token is used up: keep the new one
	return s.s.Token, nil
}

// current returns the token when it needs no refresh (ok), or an error when
// there is none.
func (s *Session) current(rejected string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.s.Token == "" {
		return "", false, ErrSignedOut
	}
	stale := s.s.Token == rejected || (!s.s.Expiry.IsZero() && s.now().Add(refreshEarly).After(s.s.Expiry))
	return s.s.Token, !stale, nil
}

// forget drops the sign-in, unless it changed meanwhile.
func (s *Session) forget(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.s.Token == token {
		s.s = SignIn{}
		Delete(s.dir)
	}
}
