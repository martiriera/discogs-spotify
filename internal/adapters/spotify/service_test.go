package spotify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/martiriera/discogs-spotify/internal/core/entities"
	"github.com/martiriera/discogs-spotify/internal/core/ports"
	"github.com/martiriera/discogs-spotify/internal/infrastructure/session"
	"github.com/martiriera/discogs-spotify/util"

	"golang.org/x/oauth2"
)

const (
	testAccessToken       = "test"
	deltaSleepArtistName  = "Delta Sleep"
	springIslandAlbumName = "Spring Island"
	spotifyPlaylistID     = "6rqhFgbbKwnb9MLmUQDhG6"
)

type StubSpotifyHTTPClient struct {
	Responses []*http.Response
	Requests  []*http.Request
	index     int
	Error     error
}

func (s *StubSpotifyHTTPClient) Do(req *http.Request) (*http.Response, error) {
	s.Requests = append(s.Requests, req)
	if s.index >= len(s.Responses) {
		return nil, s.Error
	}
	response := s.Responses[s.index]
	s.index++
	return response, s.Error
}

type MockContextProvider struct {
	token  *oauth2.Token
	userID string
}

func NewMockContextProvider(token *oauth2.Token, userID string) *MockContextProvider {
	return &MockContextProvider{
		token:  token,
		userID: userID,
	}
}

func (m *MockContextProvider) GetToken(_ context.Context) (*oauth2.Token, error) {
	return m.token, nil
}

func (m *MockContextProvider) GetUserID(_ context.Context) (string, error) {
	return m.userID, nil
}

func (m *MockContextProvider) SetUserID(_ context.Context, userID string) error {
	m.userID = userID
	return nil
}

func TestSearchAlbum(t *testing.T) {
	t.Setenv("SPOTIFY_CLIENT_ID", testAccessToken)
	t.Setenv("SPOTIFY_CLIENT_SECRET", testAccessToken)
	ctx := util.NewTestContextWithToken(session.SpotifyTokenKey, &oauth2.Token{AccessToken: testAccessToken})

	tcs := []struct {
		name     string
		request  func(service ports.SpotifyPort) ([]entities.SpotifyAlbumItem, error)
		response *http.Response
		want     []entities.SpotifyAlbumItem
	}{
		{
			name: "should return album id",
			request: func(service ports.SpotifyPort) ([]entities.SpotifyAlbumItem, error) {
				return service.SearchAlbum(ctx, entities.Album{Artist: deltaSleepArtistName, Title: springIslandAlbumName})
			},
			response: &http.Response{
				StatusCode: 200,
				Body: io.NopCloser(bytes.NewBufferString(`{
				"albums": {
					"href": "https://api.spotify.com/v1/search?offset=0\u0026limit=20\u0026query=album%3ASpring%20Island%20artist%3ADelta%20Sleep\u0026type=album",
					"items": [
						{
							"album_type": "album",
							"id": "4JeLdGuCEO9SF9SnFa9LBh",
							"name": "Spring Island",
							"uri": "spotify:album:4JeLdGuCEO9SF9SnFa9LBh",
							"artists": [
								{
									"external_urls": {
										"spotify": "https://open.spotify.com/artist/0kbYTNQb4Pb1rPbbaF0pT5"
									},
									"href": "https://api.spotify.com/v1/artists/0kbYTNQb4Pb1rPbbaF0pT5",
									"id": "0kbYTNQb4Pb1rPbbaF0pT5",
									"name": "Delta Sleep",
									"type": "artist",
									"uri": "spotify:artist:0kbYTNQb4Pb1rPbbaF0pT5"
								}
        			]
						}
					],
					"limit": 20,
					"next": null,
					"offset": 0,
					"previous": null,
					"total": 1
				}
			}`)),
			},
			want: []entities.SpotifyAlbumItem{
				{
					AlbumType: "album",
					ID:        "4JeLdGuCEO9SF9SnFa9LBh",
					Name:      springIslandAlbumName,
					URI:       "spotify:album:4JeLdGuCEO9SF9SnFa9LBh",
					Artists: []entities.SpotifyAlbumArtist{
						{
							ExternalURLs: entities.SpotifyExternalURLs{
								Spotify: "https://open.spotify.com/artist/0kbYTNQb4Pb1rPbbaF0pT5",
							},
							Href: "https://api.spotify.com/v1/artists/0kbYTNQb4Pb1rPbbaF0pT5",
							ID:   "0kbYTNQb4Pb1rPbbaF0pT5",
							Name: deltaSleepArtistName,
							Type: "artist",
							URI:  "spotify:artist:0kbYTNQb4Pb1rPbbaF0pT5",
						},
					},
				},
			},
		},
		{
			name: "should return empty string as uri when not found",
			request: func(service ports.SpotifyPort) ([]entities.SpotifyAlbumItem, error) {
				return service.SearchAlbum(ctx, entities.Album{Artist: deltaSleepArtistName, Title: springIslandAlbumName})
			},
			response: &http.Response{
				StatusCode: 200,
				Body: io.NopCloser(bytes.NewBufferString(`{
				"albums": {
					"href": "",
					"items": [],
					"limit": 20,
					"next": null,
					"offset": 0,
					"previous": null,
					"total": 1
				}
			}`)),
			},
			want: nil,
		},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			stubClient := &StubSpotifyHTTPClient{Responses: []*http.Response{tc.response}}
			contextProvider := NewMockContextProvider(&oauth2.Token{AccessToken: testAccessToken}, "wizzler")
			service := NewHTTPService(stubClient, contextProvider)

			response, err := tc.request(service)

			if err != nil {
				t.Errorf("error is not nil: %v", err)
			}
			if !reflect.DeepEqual(response, tc.want) {
				t.Errorf("got %v, want %v", response, tc.want)
			}
		})
	}
}

func TestGetUser(t *testing.T) {
	t.Setenv("SPOTIFY_CLIENT_ID", testAccessToken)
	t.Setenv("SPOTIFY_CLIENT_SECRET", testAccessToken)
	ctx := util.NewTestContextWithToken(session.SpotifyTokenKey, &oauth2.Token{AccessToken: testAccessToken})

	tcs := []struct {
		name     string
		request  func(service ports.SpotifyPort) (string, error)
		response *http.Response
		want     string
	}{
		{
			name: "should return user info",
			request: func(service ports.SpotifyPort) (string, error) {
				return service.GetUserID(ctx)
			},
			response: &http.Response{
				StatusCode: 200,
				Body: io.NopCloser(bytes.NewBufferString(`{
				"display_name": "John Doe",
				"email": "johndoe@example.com",
				"external_urls": {
					"spotify": "string"
				},
				"href": "https://api.spotify.com/v1/users/123",
				"id": "wizzler",
				"images": [
					{
						"url": "https://i.scdn.co/image/ab67616d00001e02ff9ca10b55ce82ae553c8228",
						"height": 300,
						"width": 300
					}
				],
				"type": "user",
				"uri": "spotify:user:wizzler"
				}`)),
			},
			want: "wizzler",
		},
		{
			name: "should create playlist",
			request: func(service ports.SpotifyPort) (string, error) {
				// set user id in context
				userCtx := context.WithValue(ctx, session.SpotifyUserIDKey, "wizzler")
				playlist, err := service.CreatePlaylist(userCtx, "Sunday Playlist", "Rock and Roll")
				return playlist.ID, err
			},
			response: &http.Response{
				StatusCode: 201,
				Body:       io.NopCloser(bytes.NewBufferString(`{"id": "6rqhFgbbKwnb9MLmUQDhG6"}`)),
			},
			want: "6rqhFgbbKwnb9MLmUQDhG6",
		},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			stubClient := &StubSpotifyHTTPClient{Responses: []*http.Response{tc.response}}
			contextProvider := NewMockContextProvider(&oauth2.Token{AccessToken: testAccessToken}, "wizzler")
			service := NewHTTPService(stubClient, contextProvider)
			response, err := tc.request(service)
			if err != nil {
				t.Errorf("error is not nil: %v", err)
			}
			if response != tc.want {
				t.Errorf("got %s, want %s", response, tc.want)
			}
		})
	}
}

func TestCreatePlaylist(t *testing.T) {
	t.Setenv("SPOTIFY_CLIENT_ID", testAccessToken)
	t.Setenv("SPOTIFY_CLIENT_SECRET", testAccessToken)
	ctx := util.NewTestContextWithToken(session.SpotifyTokenKey, &oauth2.Token{AccessToken: testAccessToken})

	tcs := []struct {
		name     string
		request  func(service ports.SpotifyPort) (string, error)
		response *http.Response
		want     string
	}{
		{
			name: "should create playlist",
			request: func(service ports.SpotifyPort) (string, error) {
				// set user id in context
				userCtx := context.WithValue(ctx, session.SpotifyUserIDKey, "wizzler")
				playlist, err := service.CreatePlaylist(userCtx, "Sunday Playlist", "Rock and Roll")
				return playlist.ID, err
			},
			response: &http.Response{
				StatusCode: 201,
				Body:       io.NopCloser(bytes.NewBufferString(`{"id": "6rqhFgbbKwnb9MLmUQDhG6"}`)),
			},
			want: "6rqhFgbbKwnb9MLmUQDhG6",
		},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			stubClient := &StubSpotifyHTTPClient{Responses: []*http.Response{tc.response}}
			contextProvider := NewMockContextProvider(&oauth2.Token{AccessToken: testAccessToken}, "wizzler")
			service := NewHTTPService(stubClient, contextProvider)
			response, err := tc.request(service)
			if err != nil {
				t.Errorf("error is not nil: %v", err)
			}
			if response != tc.want {
				t.Errorf("got %s, want %s", response, tc.want)
			}
		})
	}
}

func TestGetAlbumsTrackUris(t *testing.T) {
	t.Setenv("SPOTIFY_CLIENT_ID", testAccessToken)
	t.Setenv("SPOTIFY_CLIENT_SECRET", testAccessToken)
	ctx := util.NewTestContextWithToken(session.SpotifyTokenKey, &oauth2.Token{AccessToken: testAccessToken})
	stubResponse := &http.Response{
		StatusCode: 200,
		Body: io.NopCloser(bytes.NewBufferString(`{
			"albums": [
				{
					"tracks": {
						"items": [
							{
								"uri": "spotify:track:1"
							},
							{
								"uri": "spotify:track:2"
							}
						]
					}
				},
				{
					"tracks": {
						"items": [
							{
								"uri": "spotify:track:3"
							},
							{
								"uri": "spotify:track:4"
							},
							{
								"uri": "spotify:track:5"
							}
						]
					}
				}
			]
		}`)),
	}
	stubClient := &StubSpotifyHTTPClient{Responses: []*http.Response{stubResponse}}
	contextProvider := NewMockContextProvider(&oauth2.Token{AccessToken: testAccessToken}, "wizzler")
	service := NewHTTPService(stubClient, contextProvider)
	uris, err := service.GetAlbumsTrackUris(ctx, []string{"spotify:album:1", "spotify:album:2"})
	if err != nil {
		t.Errorf("did not expect error, got %v", err)
	}
	if len(uris) != 5 {
		t.Errorf("got %d uris, want 5", len(uris))
	}
}

func okResponses(n int, body string) []*http.Response {
	responses := make([]*http.Response, n)
	for i := range responses {
		responses[i] = &http.Response{
			StatusCode: http.StatusCreated,
			Body:       io.NopCloser(bytes.NewBufferString(body)),
		}
	}
	return responses
}

func TestAddToPlaylistBatches(t *testing.T) {
	ctx := util.NewTestContextWithToken(session.SpotifyTokenKey, &oauth2.Token{AccessToken: testAccessToken})

	tcs := []struct {
		name          string
		uris          int
		wantBatchLens []int
	}{
		{name: "no uris sends no request", uris: 0, wantBatchLens: []int{}},
		{name: "fits in one request", uris: 100, wantBatchLens: []int{100}},
		{name: "splits in batches of 100", uris: 205, wantBatchLens: []int{100, 100, 5}},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			//nolint:bodyclose // stub responses are closed by the service under test
			stubClient := &StubSpotifyHTTPClient{Responses: okResponses(len(tc.wantBatchLens), `{"snapshot_id": "x"}`)}
			contextProvider := NewMockContextProvider(&oauth2.Token{AccessToken: testAccessToken}, "wizzler")
			service := NewHTTPService(stubClient, contextProvider)

			uris := make([]string, tc.uris)
			for i := range uris {
				uris[i] = "spotify:track:" + strconv.Itoa(i)
			}

			if err := service.AddToPlaylist(ctx, spotifyPlaylistID, uris); err != nil {
				t.Fatalf("did not expect error, got %v", err)
			}

			gotBatchLens := []int{}
			for _, req := range stubClient.Requests {
				var body struct {
					URIs []string `json:"uris"`
				}
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					t.Fatalf("decoding request body: %v", err)
				}
				gotBatchLens = append(gotBatchLens, len(body.URIs))
			}
			if !reflect.DeepEqual(gotBatchLens, tc.wantBatchLens) {
				t.Errorf("got batches %v, want %v", gotBatchLens, tc.wantBatchLens)
			}
		})
	}
}

func TestGetAlbumsTrackUrisBatches(t *testing.T) {
	ctx := util.NewTestContextWithToken(session.SpotifyTokenKey, &oauth2.Token{AccessToken: testAccessToken})
	body := `{"albums": [{"tracks": {"items": [{"uri": "spotify:track:1"}]}}]}`
	stubClient := &StubSpotifyHTTPClient{Responses: []*http.Response{
		{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewBufferString(body))},
		{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewBufferString(body))},
	}}
	contextProvider := NewMockContextProvider(&oauth2.Token{AccessToken: testAccessToken}, "wizzler")
	service := NewHTTPService(stubClient, contextProvider)

	albums := make([]string, 25)
	for i := range albums {
		albums[i] = strconv.Itoa(i)
	}

	uris, err := service.GetAlbumsTrackUris(ctx, albums)
	if err != nil {
		t.Fatalf("did not expect error, got %v", err)
	}

	gotBatchLens := []int{}
	for _, req := range stubClient.Requests {
		gotBatchLens = append(gotBatchLens, len(strings.Split(req.URL.Query().Get("ids"), ",")))
	}
	if !reflect.DeepEqual(gotBatchLens, []int{20, 5}) {
		t.Errorf("got batches %v, want [20 5]", gotBatchLens)
	}
	if len(uris) != 2 {
		t.Errorf("got %d uris, want 2", len(uris))
	}
}

func TestServiceError(t *testing.T) {
	t.Setenv("SPOTIFY_CLIENT_ID", testAccessToken)
	t.Setenv("SPOTIFY_CLIENT_SECRET", testAccessToken)
	stubResponse := &http.Response{
		StatusCode: 400,
		Body:       io.NopCloser(bytes.NewBufferString(`{"message": "Bad Request"}`)),
	}
	stubClient := &StubSpotifyHTTPClient{Responses: []*http.Response{stubResponse}}
	ctx := util.NewTestContextWithToken(session.SpotifyTokenKey, &oauth2.Token{AccessToken: testAccessToken})

	contextProvider := NewMockContextProvider(&oauth2.Token{AccessToken: testAccessToken}, "wizzler")
	service := NewHTTPService(stubClient, contextProvider)
	_, err := service.SearchAlbum(ctx, entities.Album{Artist: "Delta Sleep", Title: springIslandAlbumName})

	want := `status: 400, body: {"message": "Bad Request"}: spotify API error`
	if err == nil {
		t.Errorf("expected error, got nil")
	}
	if err.Error() != want {
		t.Errorf("got %s, want %s", err.Error(), want)
	}
}

func TestServiceUnauthorized(t *testing.T) {
	t.Setenv("SPOTIFY_CLIENT_ID", testAccessToken)
	t.Setenv("SPOTIFY_CLIENT_SECRET", testAccessToken)
	stubResponses := []*http.Response{
		{
			StatusCode: 401,
			Body:       io.NopCloser(bytes.NewBufferString(`{"error": "Unauthorized"}`)),
		},
	}
	stubClient := &StubSpotifyHTTPClient{Responses: stubResponses}
	ctx := util.NewTestContextWithToken(session.SpotifyTokenKey, &oauth2.Token{AccessToken: testAccessToken})

	contextProvider := NewMockContextProvider(&oauth2.Token{AccessToken: testAccessToken}, "wizzler")
	service := NewHTTPService(stubClient, contextProvider)
	_, err := service.SearchAlbum(ctx, entities.Album{Artist: deltaSleepArtistName, Title: springIslandAlbumName})

	if err == nil {
		t.Errorf("did expect error, got nil")
	}
	if !errors.Is(err, ErrSpotifyUnauthorized) {
		t.Errorf("got %v, want %v", err, ErrSpotifyUnauthorized)
	}
}

func TestSearchAlbumQuery(t *testing.T) {
	tcs := []struct {
		name  string
		album entities.Album
		want  string
	}{
		{
			name:  "quotes filter values so every word belongs to the filter",
			album: entities.Album{Artist: "Violent Femmes", Title: "Violent Femmes"},
			want:  `album:"Violent Femmes" artist:"Violent Femmes"`,
		},
		{
			name:  "drops quotes and apostrophes inside values",
			album: entities.Album{Artist: "Bobby Womack", Title: `The Womack "Live" Don't Don’t`},
			want:  `album:"The Womack Live Dont Dont" artist:"Bobby Womack"`,
		},
		{
			name:  "leaves the artist out when empty",
			album: entities.Album{Title: "Pulp Fiction"},
			want:  `album:"Pulp Fiction"`,
		},
		{
			name:  "free text has no filters",
			album: entities.Album{Artist: "Os Novos Baianos", Title: "Acabou Chorare", FreeText: true},
			want:  "Os Novos Baianos Acabou Chorare",
		},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			stubClient := &StubSpotifyHTTPClient{Responses: []*http.Response{
				{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewBufferString(`{"albums": {"items": []}}`))},
			}}
			service := NewHTTPService(stubClient, NewMockContextProvider(&oauth2.Token{AccessToken: testAccessToken}, "wizzler"))

			if _, err := service.SearchAlbum(context.Background(), tc.album); err != nil {
				t.Fatalf("did not expect error, got %v", err)
			}

			query := stubClient.Requests[0].URL.Query()
			if got := query.Get("q"); got != tc.want {
				t.Errorf("got q %s, want %s", got, tc.want)
			}
			if got := query.Get("limit"); got != strconv.Itoa(searchLimit) {
				t.Errorf("got limit %s, want %d", got, searchLimit)
			}
		})
	}
}
