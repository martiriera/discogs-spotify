package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/martiriera/discogs-spotify/internal/adapters/discogs"
	"github.com/martiriera/discogs-spotify/internal/adapters/spotify"
	"github.com/martiriera/discogs-spotify/internal/core/entities"
	"github.com/martiriera/discogs-spotify/internal/infrastructure/session"
	"github.com/martiriera/discogs-spotify/internal/usecases"
)

func TestPlaylistCreateStopsWhenClientDisconnects(t *testing.T) {
	discogsServiceMock := &discogs.ServiceMock{Response: entities.MotherTwoDiscogsAlbums()}
	spotifyServiceMock := &spotify.ServiceMock{
		SearchAlbumResponses: [][]entities.SpotifyAlbumItem{
			entities.MotherSpotifyAlbums()[0:2],
			entities.MotherSpotifyAlbums()[2:4],
		},
	}
	// The client has already gone away when the handler starts.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	request := httptest.NewRequestWithContext(ctx, http.MethodPost, "/playlist",
		strings.NewReader("discogs_url=https://www.discogs.com/user/digger/collection"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response := httptest.NewRecorder()
	sessionMock := initSessionMock()
	setSessionData(t, sessionMock, request, response, session.SpotifyTokenKey,
		&oauth2.Token{AccessToken: testAccessToken, Expiry: time.Now().Add(time.Minute)})
	server := NewServer(
		usecases.NewPlaylistController(discogsServiceMock, spotifyServiceMock),
		usecases.NewSpotifyAuthenticate("client_id", "client_secret", "http://localhost:8080/auth/callback"),
		usecases.NewGetSpotifyUser(spotifyServiceMock),
		sessionMock,
	)

	server.ServeHTTP(response, request)

	if spotifyServiceMock.CreatePlaylistCalls != 0 {
		t.Errorf("playlist was created %d time(s) after the client disconnected, want 0", spotifyServiceMock.CreatePlaylistCalls)
	}
	if response.Code == http.StatusOK {
		t.Errorf("got status 200 for a canceled request")
	}
}
