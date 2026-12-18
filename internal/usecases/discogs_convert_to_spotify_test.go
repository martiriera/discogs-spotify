package usecases

import (
	"context"
	"errors"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/martiriera/discogs-spotify/internal/adapters/spotify"
	"github.com/martiriera/discogs-spotify/internal/core/entities"
	"github.com/martiriera/discogs-spotify/internal/infrastructure/session"
	"github.com/martiriera/discogs-spotify/util"
)

func BenchmarkGetAlbumUris(b *testing.B) {
	discogsResponses := entities.MotherNAlbums(300)
	spotifyServiceMock := &spotify.ServiceMock{
		SearchAlbumResponses: [][]entities.SpotifyAlbumItem{
			entities.MotherSpotifyAlbums()[0:2],
			entities.MotherSpotifyAlbums()[2:4],
		},
		SleepMillis: 600,
	}
	controller := NewDiscogsConvertToSpotify(spotifyServiceMock)
	ctx := util.NewTestContextWithToken(session.SpotifyTokenKey, &oauth2.Token{AccessToken: "test"})

	b.ResetTimer()
	for i := range b.N {
		start := time.Now()
		_, err := controller.getSpotifyAlbumIDs(ctx, discogsResponses)
		if err != nil {
			b.Errorf("did not expect error, got %v", err)
		}
		elapsed := time.Since(start).Seconds()
		b.Logf("Iteration %d took %f seconds", i, elapsed)
	}
}

// blockingSpotifyMock blocks SearchAlbum until release is closed.
type blockingSpotifyMock struct {
	errorSpotifyMock
	started chan struct{}
	release chan struct{}
}

func (m *blockingSpotifyMock) SearchAlbum(_ context.Context, _ entities.Album) ([]entities.SpotifyAlbumItem, error) {
	m.started <- struct{}{}
	<-m.release
	return nil, nil
}

// After cancellation, searches already started still hold the caller's context
// (a pooled *gin.Context in the web flow), so the call must not return before they finish.
func TestGetSpotifyAlbumIDsWaitsForInFlightSearchesOnCancel(t *testing.T) {
	mock := &blockingSpotifyMock{started: make(chan struct{}, 2), release: make(chan struct{})}
	converter := NewDiscogsConvertToSpotify(mock)
	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan error, 1)
	go func() {
		_, err := converter.getSpotifyAlbumIDs(ctx, entities.MotherTwoDiscogsAlbums())
		done <- err
	}()

	<-mock.started
	cancel()

	select {
	case err := <-done:
		t.Fatalf("returned (err: %v) while a search was still in flight", err)
	case <-time.After(300 * time.Millisecond):
	}

	close(mock.release)
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, want context.Canceled", err)
	}
}
