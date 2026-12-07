package usecases

import (
	"errors"
	"reflect"
	"testing"

	"golang.org/x/oauth2"

	"github.com/martiriera/discogs-spotify/internal/adapters/discogs"
	"github.com/martiriera/discogs-spotify/internal/adapters/spotify"
	"github.com/martiriera/discogs-spotify/internal/core/entities"
	"github.com/martiriera/discogs-spotify/internal/infrastructure/session"
	"github.com/martiriera/discogs-spotify/util"
)

const (
	testAccessToken  = "test"
	spotifyAlbumURI1 = "spotify:album:1"
)

func TestPlaylistController(t *testing.T) {
	t.Run("create playlist flow", func(t *testing.T) {
		discogsServiceMock := &discogs.ServiceMock{
			Response: entities.MotherTwoDiscogsAlbums(),
		}
		spotifyServiceMock := &spotify.ServiceMock{
			SearchAlbumResponses: [][]entities.SpotifyAlbumItem{
				entities.MotherSpotifyAlbums()[0:2],
				entities.MotherSpotifyAlbums()[2:4],
			}}
		controller := NewPlaylistController(discogsServiceMock, spotifyServiceMock)
		ctx := util.NewTestContextWithToken(session.SpotifyTokenKey, &oauth2.Token{AccessToken: testAccessToken})

		playlist, err := controller.CreatePlaylist(ctx, "https://www.discogs.com/user/digger/collection")
		if err != nil {
			t.Errorf("did not expect error, got %v", err)
		}
		if playlist.DiscogsReleases != 2 {
			t.Errorf("got %d releases, want 2", playlist.DiscogsReleases)
		}
		if playlist.SpotifyAlbums != 2 {
			t.Errorf("got %d albums, want 2", playlist.SpotifyAlbums)
		}
		if playlist.ID != "6rqhFgbbKwnb9MLmUQDhG6" {
			t.Errorf("got %s, want 6rqhFgbbKwnb9MLmUQDhG6", playlist.ID)
		}
		if playlist.URL != "https://open.spotify.com/playlist/6rqhFgbbKwnb9MLmUQDhG6" {
			t.Errorf("got %s, want https://open.spotify.com/playlist/6rqhFgbbKwnb9MLmUQDhG6", playlist.URL)
		}
	})

	t.Run("does not leak tracks between playlists", func(t *testing.T) {
		discogsServiceMock := &discogs.ServiceMock{
			Response: entities.MotherTwoDiscogsAlbums(),
		}
		spotifyServiceMock := &spotify.ServiceMock{}
		controller := NewPlaylistController(discogsServiceMock, spotifyServiceMock)
		ctx := util.NewTestContextWithToken(session.SpotifyTokenKey, &oauth2.Token{AccessToken: testAccessToken})

		for run := 1; run <= 2; run++ {
			spotifyServiceMock.CalledCount = 0
			spotifyServiceMock.AddToPlaylistCalls = nil
			spotifyServiceMock.SearchAlbumResponses = [][]entities.SpotifyAlbumItem{
				entities.MotherSpotifyAlbums()[0:2],
				entities.MotherSpotifyAlbums()[2:4],
			}

			_, err := controller.CreatePlaylist(ctx, "https://www.discogs.com/user/digger/collection")
			if err != nil {
				t.Fatalf("run %d: did not expect error, got %v", run, err)
			}

			added := 0
			for _, call := range spotifyServiceMock.AddToPlaylistCalls {
				added += len(call)
			}
			// ServiceMock.GetAlbumsTrackUris returns 2 tracks for the single album batch
			if added != 2 {
				t.Errorf("run %d: added %d tracks to playlist, want 2", run, added)
			}
		}
	})

	t.Run("filter duplicates and not founds", func(t *testing.T) {
		discogsServiceMock := &discogs.ServiceMock{}
		spotifyServiceMock := &spotify.ServiceMock{}
		uris := []string{spotifyAlbumURI1, spotifyAlbumURI1, "spotify:album:2", "", "spotify:album:3"}

		controller := NewPlaylistController(discogsServiceMock, spotifyServiceMock)
		filteredUris := controller.filterValidUnique(uris)

		if len(filteredUris) != 3 {
			t.Errorf("got %d uris, want 3", len(filteredUris))
		}

		expectedUris := []string{spotifyAlbumURI1, "spotify:album:2", "spotify:album:3"}
		if !reflect.DeepEqual(filteredUris, expectedUris) {
			t.Errorf("got %v, want %v", filteredUris, expectedUris)
		}
	})
}

func TestPlaylistControllerSpotifySearchErrors(t *testing.T) {
	t.Run("returns error when spotify search fails", func(t *testing.T) {
		discogsServiceMock := &discogs.ServiceMock{
			Response: entities.MotherTwoDiscogsAlbums(),
		}
		controller := NewPlaylistController(discogsServiceMock, &errorSpotifyMock{})
		ctx := util.NewTestContextWithToken(session.SpotifyTokenKey, &oauth2.Token{AccessToken: testAccessToken})

		_, err := controller.CreatePlaylist(ctx, "https://www.discogs.com/user/digger/collection")
		if err == nil {
			t.Fatal("expected error when spotify search fails, got nil (an empty playlist was created)")
		}
	})

	t.Run("keeps spotify unauthorized error identifiable", func(t *testing.T) {
		discogsServiceMock := &discogs.ServiceMock{
			Response: entities.MotherTwoDiscogsAlbums(),
		}
		controller := NewPlaylistController(discogsServiceMock, &errorSpotifyMock{err: spotify.ErrSpotifyUnauthorized})
		ctx := util.NewTestContextWithToken(session.SpotifyTokenKey, &oauth2.Token{AccessToken: testAccessToken})

		_, err := controller.CreatePlaylist(ctx, "https://www.discogs.com/user/digger/collection")
		// the API router redirects to login only when it can identify this error
		if !errors.Is(err, spotify.ErrSpotifyUnauthorized) {
			t.Errorf("got %v, want error wrapping %v", err, spotify.ErrSpotifyUnauthorized)
		}
	})
}
