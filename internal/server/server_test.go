package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	testUser = "testing-user"
	testPass = "testing-password"
)

func init() {
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
}

type fakeNotifier struct {
	messages []string
	err      error
}

func (f *fakeNotifier) SendMessage(_ context.Context, message string) error {
	f.messages = append(f.messages, message)
	return f.err
}

type testCase struct {
	name        string
	body        string
	user, pass  string
	noAuth      bool
	wantStatus  int
	wantMessage string // "" means no notification expected
}

func runCases(t *testing.T, path string, cases []testCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			n := &fakeNotifier{}
			h := New(Options{Username: testUser, Password: testPass, Notifier: n})

			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			if !tc.noAuth {
				user, pass := testUser, testPass
				if tc.user != "" || tc.pass != "" {
					user, pass = tc.user, tc.pass
				}
				req.SetBasicAuth(user, pass)
			}

			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.wantStatus == http.StatusUnauthorized && rec.Header().Get("WWW-Authenticate") == "" {
				t.Error("missing WWW-Authenticate header")
			}

			switch {
			case tc.wantMessage == "" && len(n.messages) != 0:
				t.Fatalf("unexpected notification(s): %q", n.messages)
			case tc.wantMessage != "" && len(n.messages) != 1:
				t.Fatalf("got %d notifications, want 1", len(n.messages))
			case tc.wantMessage != "" && n.messages[0] != tc.wantMessage:
				t.Fatalf("message = %q, want %q", n.messages[0], tc.wantMessage)
			}
		})
	}
}

func TestRadarr(t *testing.T) {
	const grab = `{"eventType":"Grab","movie":{"title":"string","year":0,"tmdbId":0}}`
	runCases(t, "/api/v1/radarr", []testCase{
		{name: "ignored event", body: grab, wantStatus: 204},
		{
			name:        "download",
			body:        `{"eventType":"Download","movie":{"title":" The Matrix ","year":1999,"tmdbId":603}}`,
			wantStatus:  204,
			wantMessage: "Now available: *The Matrix* (1999)\nhttps://www.themoviedb.org/movie/603",
		},
		{
			name:        "movie added",
			body:        `{"eventType":"MovieAdded","movie":{"title":"string","year":0,"tmdbId":0}}`,
			wantStatus:  204,
			wantMessage: "Added: *string* (0)\nhttps://www.themoviedb.org/movie/0",
		},
		{name: "invalid auth", body: grab, user: testUser, pass: "invalid-password", wantStatus: 401},
		{name: "invalid user", body: grab, user: "nope", pass: testPass, wantStatus: 401},
		{name: "missing auth", body: grab, noAuth: true, wantStatus: 401},
		{name: "missing body", body: "", wantStatus: 422},
		{name: "invalid json", body: "{", wantStatus: 422},
		{name: "missing movie", body: `{"eventType":"Download"}`, wantStatus: 422},
		{name: "missing movie field", body: `{"eventType":"Download","movie":{"title":"x","year":1}}`, wantStatus: 422},
	})
}

func TestSonarr(t *testing.T) {
	const grab = `{"eventType":"Grab","series":{"title":"string","tvdbId":0},"episodes":[
		{"title":"string","episodeNumber":0,"seasonNumber":0},
		{"title":"string","episodeNumber":1,"seasonNumber":0}]}`
	runCases(t, "/api/v1/sonarr", []testCase{
		{name: "ignored event", body: grab, wantStatus: 204},
		{
			name: "download",
			body: `{"eventType":"Download","series":{"title":"Severance ","tvdbId":371980},"episodes":[
				{"title":"a","episodeNumber":1,"seasonNumber":2},
				{"title":"b","episodeNumber":10,"seasonNumber":2}]}`,
			wantStatus:  204,
			wantMessage: "Now available: *Severance*\n- S02E01\n- S02E10\nhttps://www.thetvdb.com/dereferrer/series/371980",
		},
		{
			name:        "series added without episodes",
			body:        `{"eventType":"SeriesAdd","series":{"title":"string","tvdbId":0}}`,
			wantStatus:  204,
			wantMessage: "Added: *string*\n\nhttps://www.thetvdb.com/dereferrer/series/0",
		},
		{name: "invalid auth", body: grab, user: testUser, pass: "invalid-password", wantStatus: 401},
		{name: "missing auth", body: grab, noAuth: true, wantStatus: 401},
		{name: "missing body", body: "", wantStatus: 422},
		{name: "missing series", body: `{"eventType":"Download"}`, wantStatus: 422},
		{name: "invalid episode", body: `{"eventType":"Download","series":{"title":"x","tvdbId":1},"episodes":[{"title":"x"}]}`, wantStatus: 422},
	})
}

func TestNotifierFailure(t *testing.T) {
	n := &fakeNotifier{err: errors.New("boom")}
	h := New(Options{Username: testUser, Password: testPass, Notifier: n})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/radarr",
		strings.NewReader(`{"eventType":"Download","movie":{"title":"x","year":1,"tmdbId":1}}`))
	req.SetBasicAuth(testUser, testPass)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
}

func TestMethodAndPath(t *testing.T) {
	h := New(Options{Username: testUser, Password: testPass, Notifier: &fakeNotifier{}})

	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, "/api/v1/radarr", http.StatusMethodNotAllowed},
		{http.MethodPost, "/api/v1/unknown", http.StatusNotFound},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.SetBasicAuth(testUser, testPass)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%s %s = %d, want %d", tc.method, tc.path, rec.Code, tc.want)
		}
	}
}
