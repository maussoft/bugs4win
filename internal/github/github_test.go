package github

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fake(t *testing.T, h http.HandlerFunc) {
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	oldID, oldLogin, oldAPI := ClientID, LoginURL, APIURL
	ClientID, LoginURL, APIURL = "Iv1.test", srv.URL, srv.URL
	t.Cleanup(func() { ClientID, LoginURL, APIURL = oldID, oldLogin, oldAPI })
}

func TestDeviceFlow(t *testing.T) {
	var polls atomic.Int32
	fake(t, func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("client_id") != "Iv1.test" {
			t.Errorf("client_id = %q", r.Form.Get("client_id"))
		}
		switch r.URL.Path {
		case "/login/device/code":
			if r.Form.Has("scope") {
				t.Error("scope sent for a GitHub App")
			}
			w.Write([]byte(`{"device_code":"dc","user_code":"ABCD-1234","verification_uri":"https://github.com/login/device","expires_in":60,"interval":0}`))
		case "/login/oauth/access_token":
			if r.Form.Get("device_code") != "dc" {
				t.Errorf("device_code = %q", r.Form.Get("device_code"))
			}
			if polls.Add(1) < 2 {
				w.Write([]byte(`{"error":"authorization_pending"}`))
				return
			}
			w.Write([]byte(`{"access_token":"tok","refresh_token":"ref","expires_in":28800,"refresh_token_expires_in":15897600}`))
		default:
			http.NotFound(w, r)
		}
	})
	d, err := StartDevice(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if d.UserCode != "ABCD-1234" || d.Interval != 5 {
		t.Fatalf("device = %+v", d)
	}
	d.Interval = 0 // poll at once in the test
	tok, err := Wait(context.Background(), d)
	if err != nil || tok.Access != "tok" || tok.Refresh != "ref" {
		t.Fatalf("Wait = %+v, %v", tok, err)
	}
	if left := time.Until(tok.Expiry); left < 7*time.Hour || left > 8*time.Hour {
		t.Errorf("expiry in %v", left)
	}
	if tok.RefreshExpiry.Before(time.Now().Add(150 * 24 * time.Hour)) {
		t.Errorf("refresh expiry %v", tok.RefreshExpiry)
	}
}

func TestWaitDenied(t *testing.T) {
	fake(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"error":"access_denied"}`))
	})
	_, err := Wait(context.Background(), Device{DeviceCode: "dc", ExpiresIn: 60})
	if !errors.Is(err, ErrDenied) {
		t.Fatalf("err = %v", err)
	}
}

func TestNoClientID(t *testing.T) {
	old := ClientID
	ClientID = ""
	defer func() { ClientID = old }()
	if _, err := StartDevice(context.Background()); !errors.Is(err, ErrNoClientID) {
		t.Fatalf("err = %v", err)
	}
}

func TestCreateIssue(t *testing.T) {
	fake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/user":
			w.Write([]byte(`{"login":"octo"}`))
		case r.Method == "POST" && r.URL.Path == "/repos/maussoft/note4win/issues":
			var in struct {
				Title  string   `json:"title"`
				Labels []string `json:"labels"`
			}
			json.NewDecoder(r.Body).Decode(&in)
			if in.Title != "Crash" || len(in.Labels) != 1 {
				t.Errorf("posted %+v", in)
			}
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"number":7,"html_url":"https://github.com/maussoft/note4win/issues/7"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"message":"Not Found"}`))
		}
	})
	if login, err := User(context.Background(), "tok"); err != nil || login != "octo" {
		t.Fatalf("User = %q, %v", login, err)
	}
	if _, err := User(context.Background(), "bad"); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("bad token: %v", err)
	}
	iss := map[string]any{"title": "Crash", "body": "b", "labels": []string{"bug"}}
	c, err := CreateIssue(context.Background(), "tok", "maussoft", "note4win", iss)
	if err != nil || c.Number != 7 {
		t.Fatalf("CreateIssue = %+v, %v", c, err)
	}
	_, err = CreateIssue(context.Background(), "tok", "maussoft", "none4win", iss)
	if err == nil || !strings.Contains(err.Error(), "maussoft/none4win") {
		t.Errorf("missing repo: %v", err)
	}
}

func TestMyIssuesAndComments(t *testing.T) {
	fake(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/issues":
			if q := r.URL.Query().Get("q"); q != "is:issue author:octo org:maussoft" {
				t.Errorf("q = %q", q)
			}
			w.Write([]byte(`{"items":[{"number":3,"title":"T","html_url":"h","comments":2,
				"created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-02T00:00:00Z",
				"repository_url":"https://api.github.com/repos/maussoft/note4win"}]}`))
		case "/repos/maussoft/note4win/issues/3/comments":
			if r.URL.Query().Get("since") != "2026-12-01T12:00:00Z" {
				t.Errorf("since = %q", r.URL.Query().Get("since"))
			}
			// The first was edited after since but made before it.
			w.Write([]byte(`[{"user":{"login":"a"},"html_url":"c1","created_at":"2026-12-01T06:00:00Z"},
				{"user":{"login":"b"},"html_url":"c2","created_at":"2026-12-01T18:00:00Z"}]`))
		default:
			http.NotFound(w, r)
		}
	})
	issues, err := MyIssues(context.Background(), "tok", "octo", "maussoft")
	if err != nil || len(issues) != 1 || issues[0].Repo != "note4win" || issues[0].Comments != 2 {
		t.Fatalf("MyIssues = %+v, %v", issues, err)
	}
	since := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	cs, err := Comments(context.Background(), "tok", "maussoft", "note4win", 3, since)
	if err != nil || len(cs) != 1 || cs[0].Login != "b" || cs[0].URL != "c2" {
		t.Fatalf("Comments = %+v, %v", cs, err)
	}
}

func TestRefresh(t *testing.T) {
	fake(t, func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("grant_type") != "refresh_token" || r.Form.Has("client_secret") {
			t.Errorf("form = %v", r.Form)
		}
		switch r.Form.Get("refresh_token") {
		case "good":
			w.Write([]byte(`{"access_token":"new","refresh_token":"good2","expires_in":28800}`))
		default:
			w.Write([]byte(`{"error":"bad_refresh_token"}`))
		}
	})
	tok, err := Refresh(context.Background(), "good")
	if err != nil || tok.Access != "new" || tok.Refresh != "good2" || tok.Expiry.IsZero() {
		t.Fatalf("Refresh = %+v, %v", tok, err)
	}
	if _, err := Refresh(context.Background(), "used"); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("used refresh token: %v", err)
	}
}
