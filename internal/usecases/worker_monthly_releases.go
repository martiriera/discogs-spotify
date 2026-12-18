package usecases

import (
	"context"
	"fmt"
	"time"

	"github.com/martiriera/discogs-spotify/internal/core/entities"
	"github.com/martiriera/discogs-spotify/internal/core/ports"
)

// WorkerMonthlyReleases fetches a Discogs collection, searches each release on
// Spotify, and filters albums whose release month matches the target month.
type WorkerMonthlyReleases struct {
	discogsService ports.DiscogsPort
	spotifyService ports.SpotifyPort
}

func NewWorkerMonthlyReleases(d ports.DiscogsPort, s ports.SpotifyPort) *WorkerMonthlyReleases {
	return &WorkerMonthlyReleases{
		discogsService: d,
		spotifyService: s,
	}
}

// MonthlyRelease holds the data needed for the email digest.
type MonthlyRelease struct {
	Artist      string
	Title       string
	ReleaseDate string
	SpotifyURL  string
}

const (
	releaseDatePrecisionDay   = "day"
	releaseDatePrecisionMonth = "month"
)

// Run fetches the collection at discogsURL and returns albums released in targetMonth.
func (w *WorkerMonthlyReleases) Run(ctx context.Context, discogsURL string, targetMonth time.Month) ([]MonthlyRelease, error) {
	parsed, err := parseDiscogsURL(discogsURL)
	if err != nil {
		return nil, fmt.Errorf("parsing discogs URL: %w", err)
	}

	processor := NewDiscogsProcessURL(w.discogsService)
	releases, err := processor.processDiscogsURL(ctx, parsed)
	if err != nil {
		return nil, fmt.Errorf("fetching discogs releases: %w", err)
	}

	albumItems, err := matchSpotifyAlbums(ctx, w.spotifyService, releases)
	if err != nil {
		return nil, fmt.Errorf("searching spotify albums: %w", err)
	}

	return filterByMonth(albumItems, targetMonth), nil
}

// filterByMonth keeps albums whose Spotify release_date month matches targetMonth.
// Albums with year-only precision are skipped.
func filterByMonth(items []entities.SpotifyAlbumItem, targetMonth time.Month) []MonthlyRelease {
	seen := make(map[string]struct{})
	var result []MonthlyRelease

	for i := range items {
		item := &items[i]
		if _, ok := seen[item.ID]; ok {
			continue
		}

		releaseMonth, ok := parseReleaseMonth(item.ReleaseDate, item.ReleaseDatePrecision)
		if !ok {
			continue
		}

		if releaseMonth == targetMonth {
			seen[item.ID] = struct{}{}
			artist := ""
			if len(item.Artists) > 0 {
				artist = item.Artists[0].Name
			}
			result = append(result, MonthlyRelease{
				Artist:      artist,
				Title:       item.Name,
				ReleaseDate: item.ReleaseDate,
				SpotifyURL:  item.ExternalURLs.Spotify,
			})
		}
	}

	return result
}

// parseReleaseMonth extracts the month from a Spotify release_date string.
// Returns (month, true) for "day" and "month" precision; (0, false) otherwise.
func parseReleaseMonth(releaseDate, precision string) (time.Month, bool) {
	switch precision {
	case releaseDatePrecisionDay:
		t, err := time.Parse("2006-01-02", releaseDate)
		if err != nil {
			return 0, false
		}
		return t.Month(), true
	case releaseDatePrecisionMonth:
		t, err := time.Parse("2006-01", releaseDate)
		if err != nil {
			return 0, false
		}
		return t.Month(), true
	default:
		return 0, false
	}
}
