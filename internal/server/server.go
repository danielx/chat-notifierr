// Package server implements the HTTP API that receives Sonarr and Radarr
// webhooks and forwards them as chat notifications.
package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
)

// maxBodyBytes caps the size of an incoming webhook body.
const maxBodyBytes = 1 << 20

// Notifier delivers a text message to a chat.
type Notifier interface {
	SendMessage(ctx context.Context, message string) error
}

// Options configures the handler returned by New.
type Options struct {
	Username string
	Password string
	Notifier Notifier
	// GoogleCloudProject enables Cloud Trace correlation in logs.
	GoogleCloudProject string
}

// New returns the application's HTTP handler.
func New(opts Options) http.Handler {
	s := &server{
		username: sha256.Sum256([]byte(opts.Username)),
		password: sha256.Sum256([]byte(opts.Password)),
		notifier: opts.Notifier,
	}

	mux := http.NewServeMux()
	mux.Handle("POST /api/v1/radarr", s.requireBasicAuth(s.handleRadarr))
	mux.Handle("POST /api/v1/sonarr", s.requireBasicAuth(s.handleSonarr))

	return withLogging(mux, opts.GoogleCloudProject)
}

type server struct {
	username [sha256.Size]byte
	password [sha256.Size]byte
	notifier Notifier
}

// requireBasicAuth rejects requests that don't carry the configured
// credentials. Hashing both sides first keeps the comparison constant time
// regardless of input length.
func (s *server) requireBasicAuth(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		u := sha256.Sum256([]byte(user))
		p := sha256.Sum256([]byte(pass))
		userOK := subtle.ConstantTimeCompare(u[:], s.username[:])
		passOK := subtle.ConstantTimeCompare(p[:], s.password[:])
		if !ok || userOK&passOK != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="chat-notifierr"`)
			writeDetail(w, http.StatusUnauthorized, "incorrect username or password")
			return
		}
		next(w, r)
	})
}

// decodeEvent reads a JSON body into v and validates it. On failure it writes
// a 422 response and returns false.
func decodeEvent(w http.ResponseWriter, r *http.Request, v interface{ validate() error }) bool {
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(v)
	if err == nil {
		err = v.validate()
	}
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeDetail(w, http.StatusRequestEntityTooLarge, "request body too large")
			return false
		}
		writeDetail(w, http.StatusUnprocessableEntity, fmt.Sprintf("invalid request body: %v", err))
		return false
	}
	return true
}

// notify sends message and writes the response for a handled event.
func (s *server) notify(w http.ResponseWriter, r *http.Request, message string) {
	if err := s.notifier.SendMessage(r.Context(), message); err != nil {
		slog.ErrorContext(r.Context(), "failed to send notification", "error", err)
		internalError(w)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeDetail(w http.ResponseWriter, status int, detail string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"detail": detail})
}

// eventLabel returns the notification prefix for an event that should be
// notified, or "" if the event type is ignored.
func eventLabel(eventType, addedType string) string {
	switch eventType {
	case "Download":
		return "Now available"
	case addedType:
		return "Added"
	}
	return ""
}
