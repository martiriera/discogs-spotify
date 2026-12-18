package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/martiriera/discogs-spotify/internal/adapters/discogs"
	"github.com/martiriera/discogs-spotify/internal/adapters/spotify"
	"github.com/martiriera/discogs-spotify/internal/core/entities"
	"github.com/martiriera/discogs-spotify/internal/core/ports"
	"github.com/martiriera/discogs-spotify/internal/infrastructure/session"
	"github.com/martiriera/discogs-spotify/internal/usecases"
)

const (
	collectionURL = "https://www.discogs.com/user/digger/collection"
	playlistPath  = "/playlist"
)

// unauthorizedSpotifyMock behaves like spotify.ServiceMock but Spotify rejects
// the token when the playlist is created.
type unauthorizedSpotifyMock struct {
	spotify.ServiceMock
}

func (*unauthorizedSpotifyMock) CreatePlaylist(_ context.Context, _, _ string) (entities.SpotifyPlaylist, error) {
	return entities.SpotifyPlaylist{}, spotify.ErrSpotifyUnauthorized
}

type errorTestCase struct {
	discogsService ports.DiscogsPort
	spotifyService ports.SpotifyPort
	withToken      bool
	htmx           bool
	method         string
	path           string
	form           string
}

func serveErrorTestCase(t *testing.T, tc *errorTestCase) *httptest.ResponseRecorder {
	t.Helper()
	if tc.discogsService == nil {
		tc.discogsService = &discogs.ServiceMock{Response: entities.MotherTwoDiscogsAlbums()}
	}
	if tc.spotifyService == nil {
		tc.spotifyService = &spotify.ServiceMock{}
	}

	var body *strings.Reader
	if tc.form != "" {
		body = strings.NewReader(tc.form)
	} else {
		body = strings.NewReader("")
	}
	request := httptest.NewRequestWithContext(context.Background(), tc.method, tc.path, body)
	if tc.form != "" {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if tc.htmx {
		request.Header.Set("HX-Request", "true")
	}
	response := httptest.NewRecorder()

	sessionMock := initSessionMock()
	if tc.withToken {
		setSessionData(t, sessionMock, request, response, session.SpotifyTokenKey,
			&oauth2.Token{AccessToken: testAccessToken, Expiry: time.Now().Add(time.Minute)})
	}

	server := NewServer(
		usecases.NewPlaylistController(tc.discogsService, tc.spotifyService),
		usecases.NewSpotifyAuthenticate("client_id", "client_secret", "http://localhost:8080/auth/callback"),
		usecases.NewGetSpotifyUser(tc.spotifyService),
		sessionMock,
	)
	server.ServeHTTP(response, request)
	return response
}

func assertErrorBody(t *testing.T, response *httptest.ResponseRecorder, want string) {
	t.Helper()
	var body map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not JSON: %q", response.Body.String())
	}
	if body["error"] != want {
		t.Errorf("got error message %q, want %q", body["error"], want)
	}
}

func TestPlaylistCreateErrorResponses(t *testing.T) {
	tcs := []struct {
		name        string
		tc          errorTestCase
		wantStatus  int
		wantMessage string
	}{
		{
			name:        "missing URL",
			tc:          errorTestCase{form: "discogs_url="},
			wantStatus:  http.StatusBadRequest,
			wantMessage: msgMissingDiscogsURL,
		},
		{
			name:        "not a Discogs URL",
			tc:          errorTestCase{form: "discogs_url=https://example.com/foo"},
			wantStatus:  http.StatusBadRequest,
			wantMessage: msgInvalidDiscogsURL,
		},
		{
			name: "private Discogs collection",
			tc: errorTestCase{
				form:           "discogs_url=" + collectionURL,
				discogsService: &discogs.ServiceMock{Error: discogs.ErrUnauthorized},
			},
			wantStatus:  http.StatusUnauthorized,
			wantMessage: msgDiscogsPrivate,
		},
		{
			name: "unknown Discogs user",
			tc: errorTestCase{
				form:           "discogs_url=" + collectionURL,
				discogsService: &discogs.ServiceMock{Error: discogs.ErrNotFound},
			},
			wantStatus:  http.StatusNotFound,
			wantMessage: msgDiscogsNotFound,
		},
		{
			name: "empty Discogs collection",
			tc: errorTestCase{
				form:           "discogs_url=" + collectionURL,
				discogsService: &discogs.ServiceMock{Response: []entities.DiscogsRelease{}},
			},
			wantStatus:  http.StatusUnprocessableEntity,
			wantMessage: msgNoReleases,
		},
		{
			name: "unexpected Discogs failure hides details",
			tc: errorTestCase{
				form:           "discogs_url=" + collectionURL,
				discogsService: &discogs.ServiceMock{Error: errors.New("status: 503, body: secret upstream detail")},
			},
			wantStatus:  http.StatusInternalServerError,
			wantMessage: msgInternal,
		},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			tc.tc.method, tc.tc.path, tc.tc.withToken = http.MethodPost, playlistPath, true
			response := serveErrorTestCase(t, &tc.tc)

			assertResponseStatus(t, response.Code, tc.wantStatus)
			assertErrorBody(t, response, tc.wantMessage)
		})
	}
}

func TestLoginRedirects(t *testing.T) {
	tcs := []struct {
		name         string
		tc           errorTestCase
		wantStatus   int
		wantHeader   string
		wantLocation string
	}{
		{
			name: "htmx playlist request with Spotify token rejected",
			tc: errorTestCase{
				method: http.MethodPost, path: playlistPath, form: "discogs_url=" + collectionURL,
				withToken: true, htmx: true, spotifyService: &unauthorizedSpotifyMock{},
			},
			wantStatus: http.StatusUnauthorized,
			wantHeader: loginPath,
		},
		{
			name: "htmx playlist request without session",
			tc: errorTestCase{
				method: http.MethodPost, path: playlistPath, form: "discogs_url=" + collectionURL,
				htmx: true,
			},
			wantStatus: http.StatusUnauthorized,
			wantHeader: loginPath,
		},
		{
			name: "plain playlist request with Spotify token rejected",
			tc: errorTestCase{
				method: http.MethodPost, path: playlistPath, form: "discogs_url=" + collectionURL,
				withToken: true, spotifyService: &unauthorizedSpotifyMock{},
			},
			wantStatus:   http.StatusFound,
			wantLocation: loginPath,
		},
		{
			name:         "page request without session",
			tc:           errorTestCase{method: http.MethodGet, path: "/home"},
			wantStatus:   http.StatusFound,
			wantLocation: loginPath,
		},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			response := serveErrorTestCase(t, &tc.tc)

			assertResponseStatus(t, response.Code, tc.wantStatus)
			if got := response.Header().Get("HX-Redirect"); got != tc.wantHeader {
				t.Errorf("got HX-Redirect %q, want %q", got, tc.wantHeader)
			}
			if got := response.Header().Get("Location"); got != tc.wantLocation {
				t.Errorf("got Location %q, want %q", got, tc.wantLocation)
			}
		})
	}
}

func TestAuthCallbackErrors(t *testing.T) {
	t.Run("user denies access goes back to the start page", func(t *testing.T) {
		response := serveErrorTestCase(t, &errorTestCase{method: http.MethodGet, path: "/auth/callback?error=access_denied"})

		assertResponseStatus(t, response.Code, http.StatusFound)
		if got := response.Header().Get("Location"); got != "/" {
			t.Errorf("got Location %q, want %q", got, "/")
		}
	})

	t.Run("state mismatch is a bad request", func(t *testing.T) {
		response := serveErrorTestCase(t, &errorTestCase{method: http.MethodGet, path: "/auth/callback?code=abc&state=wrong"})

		assertResponseStatus(t, response.Code, http.StatusBadRequest)
		assertErrorBody(t, response, msgLoginFailed)
	})

	t.Run("missing code is a bad request", func(t *testing.T) {
		response := serveErrorTestCase(t, &errorTestCase{method: http.MethodGet, path: "/auth/callback"})

		assertResponseStatus(t, response.Code, http.StatusBadRequest)
		assertErrorBody(t, response, msgLoginFailed)
	})
}
