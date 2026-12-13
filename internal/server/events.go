package server

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
)

// Required fields are pointers so a missing field can be told apart from a
// zero value.

type radarrEvent struct {
	EventType *string `json:"eventType"`
	Movie     *struct {
		Title  *string `json:"title"`
		Year   *int    `json:"year"`
		TmdbID *int    `json:"tmdbId"`
	} `json:"movie"`
}

func (e *radarrEvent) validate() error {
	var missing []string
	if e.EventType == nil {
		missing = append(missing, "eventType")
	}
	if e.Movie == nil {
		missing = append(missing, "movie")
	} else {
		if e.Movie.Title == nil {
			missing = append(missing, "movie.title")
		}
		if e.Movie.Year == nil {
			missing = append(missing, "movie.year")
		}
		if e.Movie.TmdbID == nil {
			missing = append(missing, "movie.tmdbId")
		}
	}
	return missingErr(missing)
}

type sonarrEvent struct {
	EventType *string `json:"eventType"`
	Series    *struct {
		Title  *string `json:"title"`
		TvdbID *int    `json:"tvdbId"`
	} `json:"series"`
	Episodes []struct {
		Title         *string `json:"title"`
		EpisodeNumber *int    `json:"episodeNumber"`
		SeasonNumber  *int    `json:"seasonNumber"`
	} `json:"episodes"`
}

func (e *sonarrEvent) validate() error {
	var missing []string
	if e.EventType == nil {
		missing = append(missing, "eventType")
	}
	if e.Series == nil {
		missing = append(missing, "series")
	} else {
		if e.Series.Title == nil {
			missing = append(missing, "series.title")
		}
		if e.Series.TvdbID == nil {
			missing = append(missing, "series.tvdbId")
		}
	}
	for i, ep := range e.Episodes {
		if ep.Title == nil {
			missing = append(missing, fmt.Sprintf("episodes[%d].title", i))
		}
		if ep.EpisodeNumber == nil {
			missing = append(missing, fmt.Sprintf("episodes[%d].episodeNumber", i))
		}
		if ep.SeasonNumber == nil {
			missing = append(missing, fmt.Sprintf("episodes[%d].seasonNumber", i))
		}
	}
	return missingErr(missing)
}

func missingErr(fields []string) error {
	if len(fields) == 0 {
		return nil
	}
	return errors.New("missing required fields: " + strings.Join(fields, ", "))
}

func (s *server) handleRadarr(w http.ResponseWriter, r *http.Request) {
	var event radarrEvent
	if !decodeEvent(w, r, &event) {
		return
	}
	m := event.Movie
	slog.InfoContext(r.Context(), "radarr event",
		"eventType", *event.EventType, "title", *m.Title, "year", *m.Year, "tmdbId", *m.TmdbID)

	label := eventLabel(*event.EventType, "MovieAdded")
	if label == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	s.notify(w, r, fmt.Sprintf("%s: *%s* (%d)\nhttps://www.themoviedb.org/movie/%d",
		label, strings.TrimSpace(*m.Title), *m.Year, *m.TmdbID))
}

func (s *server) handleSonarr(w http.ResponseWriter, r *http.Request) {
	var event sonarrEvent
	if !decodeEvent(w, r, &event) {
		return
	}
	sr := event.Series
	slog.InfoContext(r.Context(), "sonarr event",
		"eventType", *event.EventType, "title", *sr.Title, "tvdbId", *sr.TvdbID, "episodes", len(event.Episodes))

	label := eventLabel(*event.EventType, "SeriesAdd")
	if label == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	items := make([]string, len(event.Episodes))
	for i, ep := range event.Episodes {
		items[i] = fmt.Sprintf("- S%02dE%02d", *ep.SeasonNumber, *ep.EpisodeNumber)
	}

	s.notify(w, r, fmt.Sprintf("%s: *%s*\n%s\nhttps://www.thetvdb.com/dereferrer/series/%d",
		label, strings.TrimSpace(*sr.Title), strings.Join(items, "\n"), *sr.TvdbID))
}
