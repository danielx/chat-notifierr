package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
)

type traceKey struct{}

// NewLogger returns a text logger for local use, or, when googleCloudProject
// is set, a JSON logger in the format Google Cloud Logging expects
// ("severity", "message", and the trace attribute added by the middleware).
func NewLogger(w io.Writer, googleCloudProject string) *slog.Logger {
	if googleCloudProject == "" {
		return slog.New(slog.NewTextHandler(w, nil))
	}

	h := slog.NewJSONHandler(w, &slog.HandlerOptions{
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if len(groups) > 0 {
				return a
			}
			switch a.Key {
			case slog.LevelKey:
				a.Key = "severity"
				if lvl, ok := a.Value.Any().(slog.Level); ok && lvl == slog.LevelWarn {
					a.Value = slog.StringValue("WARNING")
				}
			case slog.MessageKey:
				a.Key = "message"
			}
			return a
		},
	})
	return slog.New(traceHandler{h})
}

// traceHandler adds the Cloud Trace attribute stored in the context by the
// logging middleware to each record.
type traceHandler struct{ slog.Handler }

func (h traceHandler) Handle(ctx context.Context, r slog.Record) error {
	if trace, ok := ctx.Value(traceKey{}).(string); ok {
		r.AddAttrs(slog.String("logging.googleapis.com/trace", trace))
	}
	return h.Handler.Handle(ctx, r)
}

func (h traceHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return traceHandler{h.Handler.WithAttrs(attrs)}
}

func (h traceHandler) WithGroup(name string) slog.Handler {
	return traceHandler{h.Handler.WithGroup(name)}
}

// withLogging attaches the Cloud Trace id to the request context and turns
// panics into a logged 500 response.
func withLogging(next http.Handler, googleCloudProject string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if googleCloudProject != "" {
			if header := r.Header.Get("X-Cloud-Trace-Context"); header != "" {
				traceID, _, _ := strings.Cut(header, "/")
				ctx := context.WithValue(r.Context(), traceKey{},
					"projects/"+googleCloudProject+"/traces/"+traceID)
				r = r.WithContext(ctx)
			}
		}

		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				slog.ErrorContext(r.Context(), "panic serving request",
					"panic", rec, "stack", string(debug.Stack()))
				internalError(w)
			}
		}()

		next.ServeHTTP(w, r)
	})
}

func internalError(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusInternalServerError)
	_, _ = io.WriteString(w, "internal server error")
}
