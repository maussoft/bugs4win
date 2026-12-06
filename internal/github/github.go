// Package github signs the user in to GitHub with the device flow and
// creates issues as that user.
//
// The device flow suits a desktop program: it needs no client secret and no
// local web server. bugs4win shows a short code, the user enters it on
// github.com/login/device, approves, and bugs4win receives a token.
//
// ClientID belongs to the GitHub App "bugs4win" of maussoft, with only the
// repository permission "Issues: read and write" and "Enable Device Flow"
// switched on, installed on the repositories of the series. Its tokens can
// do nothing but issues, and only in those repositories. (An OAuth App works
// too, with Scope "public_repo", but that token could also change every
// public repository of the user.)
package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	// ClientID is the client ID of the GitHub App; it is not a secret.
	ClientID = "Iv23liSzN0bLnJAYZtK6"
	// Scope is empty for a GitHub App, whose permissions are set on the app.
	Scope = ""

	// The endpoints, variables for the tests.
	LoginURL = "https://github.com"
	APIURL   = "https://api.github.com"
)

// UserAgent is sent with every request, "bugs4win/<version>".
var UserAgent = "bugs4win"

// ErrUnauthorized means the token is not (or no longer) valid: sign in again.
var ErrUnauthorized = errors.New("github: the sign-in is no longer valid")

// ErrNoClientID means the program was built without a GitHub App.
var ErrNoClientID = errors.New("this build of bugs4win has no GitHub client ID")

var client = &http.Client{Timeout: 30 * time.Second}

// Device is a started sign-in.
type Device struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

// StartDevice asks GitHub for a code that the user enters on github.com.
func StartDevice(ctx context.Context) (Device, error) {
	if ClientID == "" {
		return Device{}, ErrNoClientID
	}
	form := url.Values{"client_id": {ClientID}}
	if Scope != "" {
		form.Set("scope", Scope)
	}
	var d Device
	if err := postForm(ctx, LoginURL+"/login/device/code", form, &d); err != nil {
		return Device{}, err
	}
	if d.DeviceCode == "" || d.UserCode == "" {
		return Device{}, errors.New("github: no device code in the answer")
	}
	if !strings.HasPrefix(d.VerificationURI, "https://") {
		d.VerificationURI = "https://github.com/login/device"
	}
	if d.Interval < 1 {
		d.Interval = 5
	}
	if d.ExpiresIn < 1 {
		d.ExpiresIn = 900
	}
	return d, nil
}

// ErrDenied means the user pressed Cancel on github.com.
var ErrDenied = errors.New("the sign-in was cancelled on GitHub")

// ErrExpired means the code was not entered in time.
var ErrExpired = errors.New("the code expired, start again")

// Token is a user access token. A GitHub App with expiring tokens (the
// default) gives one that lasts 8 hours and a refresh token that lasts 6
// months; without expiry the times are zero and there is no refresh token.
type Token struct {
	Access        string
	Refresh       string
	Expiry        time.Time // of Access; zero is never
	RefreshExpiry time.Time // of Refresh; zero is never
}

// tokenReply is the answer of login/oauth/access_token.
type tokenReply struct {
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	ExpiresIn        int64  `json:"expires_in"`
	RefreshExpiresIn int64  `json:"refresh_token_expires_in"`
	Error            string `json:"error"`
	Description      string `json:"error_description"`
	Interval         int    `json:"interval"`
}

func (r tokenReply) token(now time.Time) Token {
	t := Token{Access: r.AccessToken, Refresh: r.RefreshToken}
	if r.ExpiresIn > 0 {
		t.Expiry = now.Add(time.Duration(r.ExpiresIn) * time.Second)
	}
	if r.RefreshExpiresIn > 0 {
		t.RefreshExpiry = now.Add(time.Duration(r.RefreshExpiresIn) * time.Second)
	}
	return t
}

// Wait polls GitHub until the user approved the sign-in, and returns the
// token. It ends with ctx.
func Wait(ctx context.Context, d Device) (Token, error) {
	interval := time.Duration(d.Interval) * time.Second
	deadline := time.Now().Add(time.Duration(d.ExpiresIn) * time.Second)
	form := url.Values{
		"client_id":   {ClientID},
		"device_code": {d.DeviceCode},
		"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
	}
	for {
		select {
		case <-ctx.Done():
			return Token{}, ctx.Err()
		case <-time.After(interval):
		}
		if time.Now().After(deadline) {
			return Token{}, ErrExpired
		}
		var r tokenReply
		if err := postForm(ctx, LoginURL+"/login/oauth/access_token", form, &r); err != nil {
			if ctx.Err() != nil {
				return Token{}, ctx.Err()
			}
			continue // a network hiccup: try again at the next interval
		}
		switch r.Error {
		case "":
			if r.AccessToken == "" {
				return Token{}, errors.New("github: no token in the answer")
			}
			return r.token(time.Now()), nil
		case "authorization_pending":
		case "slow_down":
			if r.Interval > 0 {
				interval = time.Duration(r.Interval) * time.Second
			} else {
				interval += 5 * time.Second
			}
		case "expired_token":
			return Token{}, ErrExpired
		case "access_denied":
			return Token{}, ErrDenied
		default:
			return Token{}, r.err()
		}
	}
}

func (r tokenReply) err() error {
	if r.Description != "" {
		return fmt.Errorf("github: %s", r.Description)
	}
	return fmt.Errorf("github: %s", r.Error)
}

// Refresh trades a refresh token for a new token. A token from the device
// flow needs no client secret for this. The refresh token is used up: the
// old token and refresh token stop working, so keep the new ones. It
// returns ErrUnauthorized when the refresh token is no longer valid, which
// means signing in again.
func Refresh(ctx context.Context, refresh string) (Token, error) {
	form := url.Values{
		"client_id":     {ClientID},
		"grant_type":    {"refresh_token"},
		"refresh_token": {refresh},
	}
	var r tokenReply
	if err := postForm(ctx, LoginURL+"/login/oauth/access_token", form, &r); err != nil {
		return Token{}, err
	}
	switch {
	case r.Error == "bad_refresh_token" || r.Error == "unauthorized" || r.Error == "incorrect_client_credentials":
		return Token{}, ErrUnauthorized
	case r.Error != "":
		return Token{}, r.err()
	case r.AccessToken == "":
		return Token{}, errors.New("github: no token in the answer")
	}
	return r.token(time.Now()), nil
}

func postForm(ctx context.Context, u string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, "POST", u, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", UserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("github: %s", resp.Status)
	}
	return json.Unmarshal(data, out)
}

// User returns the login of the user of a token.
func User(ctx context.Context, token string) (string, error) {
	var u struct {
		Login string `json:"login"`
	}
	if err := api(ctx, token, "GET", "/user", nil, http.StatusOK, &u); err != nil {
		return "", err
	}
	if u.Login == "" {
		return "", errors.New("github: no login in the answer")
	}
	return u.Login, nil
}

// Created is an issue that was created.
type Created struct {
	Number int    `json:"number"`
	URL    string `json:"html_url"`
}

// CreateIssue posts an issue (title, body, labels; see package issue) to
// owner/repo.
func CreateIssue(ctx context.Context, token, owner, repo string, issue any) (Created, error) {
	var c Created
	path := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/issues"
	err := api(ctx, token, "POST", path, issue, http.StatusCreated, &c)
	if se, ok := errors.AsType[*StatusError](err); ok {
		switch se.Code {
		case http.StatusNotFound, http.StatusForbidden:
			if strings.Contains(strings.ToLower(se.Message), "rate limit") {
				break
			}
			return c, fmt.Errorf("bugs4win may not create issues in %s/%s. "+
				"The repository may not exist, have issues switched off, or the bugs4win app may not be installed on it. (%s)",
				owner, repo, se.Message)
		case http.StatusGone:
			return c, fmt.Errorf("%s/%s has issues switched off", owner, repo)
		}
	}
	return c, err
}

// StatusError is an answer of the API that was not a success.
type StatusError struct {
	Code    int
	Message string
}

func (e *StatusError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("github: %d %s", e.Code, http.StatusText(e.Code))
	}
	return fmt.Sprintf("github: %s", e.Message)
}

func api(ctx context.Context, token, method, path string, in any, want int, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = strings.NewReader(string(data))
	}
	req, err := http.NewRequestWithContext(ctx, method, APIURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", UserAgent)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if resp.StatusCode != want {
		var e struct {
			Message string `json:"message"`
		}
		json.Unmarshal(data, &e)
		return &StatusError{Code: resp.StatusCode, Message: e.Message}
	}
	return json.Unmarshal(data, out)
}

// Issue is an issue found by MyIssues.
type Issue struct {
	Repo      string    // note4win
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	URL       string    `json:"html_url"`
	Comments  int       `json:"comments"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	RepoURL   string    `json:"repository_url"`
}

// MyIssues lists the issues that login opened in the repositories of
// owner, the most recently updated first (at most 100).
func MyIssues(ctx context.Context, token, login, owner string) ([]Issue, error) {
	q := url.Values{
		"q":        {"is:issue author:" + login + " org:" + owner},
		"sort":     {"updated"},
		"order":    {"desc"},
		"per_page": {"100"},
	}
	var r struct {
		Items []Issue `json:"items"`
	}
	if err := api(ctx, token, "GET", "/search/issues?"+q.Encode(), nil, http.StatusOK, &r); err != nil {
		return nil, err
	}
	for i := range r.Items {
		u := r.Items[i].RepoURL
		r.Items[i].Repo = u[strings.LastIndex(u, "/")+1:]
	}
	return r.Items, nil
}

// Comment is a comment on an issue.
type Comment struct {
	Login     string
	URL       string
	CreatedAt time.Time
}

// Comments lists the comments on an issue made after since (at most 100).
func Comments(ctx context.Context, token, owner, repo string, number int, since time.Time) ([]Comment, error) {
	path := fmt.Sprintf("/repos/%s/%s/issues/%d/comments?per_page=100&since=%s",
		url.PathEscape(owner), url.PathEscape(repo), number, url.QueryEscape(since.UTC().Format(time.RFC3339)))
	var raw []struct {
		User struct {
			Login string `json:"login"`
		} `json:"user"`
		URL       string    `json:"html_url"`
		CreatedAt time.Time `json:"created_at"`
	}
	if err := api(ctx, token, "GET", path, nil, http.StatusOK, &raw); err != nil {
		return nil, err
	}
	out := make([]Comment, 0, len(raw))
	for _, c := range raw {
		// since filters on the update time: keep only comments made later.
		if c.CreatedAt.After(since) {
			out = append(out, Comment{Login: c.User.Login, URL: c.URL, CreatedAt: c.CreatedAt})
		}
	}
	return out, nil
}
