package spotify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	httpClient "github.com/martiriera/discogs-spotify/internal/adapters/client"
	"github.com/martiriera/discogs-spotify/internal/core/entities"
	errorWrapper "github.com/martiriera/discogs-spotify/internal/core/errors"
	"github.com/martiriera/discogs-spotify/internal/core/ports"
)

var (
	ErrSpotifyAPI             = errorWrapper.New("spotify API error")
	ErrSpotifyUnauthorized    = errorWrapper.New("spotify unauthorized error")
	ErrSpotifyInvalidResponse = errorWrapper.New("spotify invalid response error")
)

type HTTPService struct {
	client          httpClient.HTTPClient
	contextProvider ports.ContextPort
}

const (
	basePath = "https://api.spotify.com/v1"

	// Spotify Web API limits per request.
	maxAlbumsPerGet = 20
	maxTracksPerAdd = 100

	// searchLimit is how many albums a search returns. More candidates cost
	// nothing extra: it is still one request.
	searchLimit = 10
)

func NewHTTPService(client httpClient.HTTPClient, contextProvider ports.ContextPort) *HTTPService {
	return &HTTPService{
		client:          client,
		contextProvider: contextProvider,
	}
}

// SearchAlbum returns up to searchLimit albums that Spotify finds for album,
// most relevant first.
func (s *HTTPService) SearchAlbum(ctx context.Context, album entities.Album) ([]entities.SpotifyAlbumItem, error) {
	params := url.Values{}
	params.Set("q", searchQuery(album))
	params.Set("type", "album")
	params.Set("limit", strconv.Itoa(searchLimit))
	route := basePath + "/search?" + params.Encode()

	resp, err := doRequest[entities.SpotifySearchResponse](ctx, s, http.MethodGet, route, nil)
	if err != nil {
		return nil, err
	}

	if len(resp.Albums.Items) == 0 {
		return nil, nil
	}

	return resp.Albums.Items, nil
}

// filterValueReplacer removes the characters that break a quoted filter value.
var filterValueReplacer = strings.NewReplacer(`"`, "", "'", "", "’", "", "‘", "")

// searchQuery builds Spotify's q parameter. Filter values are quoted: unquoted,
// only the first word belongs to the filter, so album:Violent Femmes
// artist:Violent Femmes finds nothing while the quoted form finds the album.
// Apostrophes are dropped from them: album:"Boys Don't Cry" misses the album
// that album:"Boys Dont Cry" finds.
func searchQuery(album entities.Album) string {
	if album.FreeText {
		return strings.TrimSpace(album.Artist + " " + album.Title)
	}

	title := filterValueReplacer.Replace(album.Title)
	artist := filterValueReplacer.Replace(album.Artist)
	query := `album:"` + title + `"`
	if artist != "" {
		query += ` artist:"` + artist + `"`
	}
	return query
}

func (s *HTTPService) GetUserID(ctx context.Context) (string, error) {
	userID, err := s.contextProvider.GetUserID(ctx)
	if err == nil && userID != "" {
		return userID, nil
	}

	resp, err := doRequest[entities.SpotifyUserResponse](ctx, s, http.MethodGet, basePath+"/me", nil)
	if err != nil {
		return "", err
	}

	if err := s.contextProvider.SetUserID(ctx, resp.ID); err != nil {
		return "", errorWrapper.Wrap(err, "error setting spotify user id in context")
	}

	return resp.ID, nil
}

func (s *HTTPService) CreatePlaylist(ctx context.Context, name, description string) (entities.SpotifyPlaylist, error) {
	userID, err := s.GetUserID(ctx)
	if err != nil {
		return entities.SpotifyPlaylist{}, err
	}

	route := fmt.Sprintf("%s/users/%s/playlists", basePath, userID)

	reqBody := map[string]any{
		"name":        name,
		"description": description,
		"public":      false,
	}

	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		return entities.SpotifyPlaylist{}, errorWrapper.Wrap(err, "error marshaling request body")
	}

	resp, err := doRequest[entities.SpotifyPlaylistResponse](ctx, s, http.MethodPost, route, bytes.NewBuffer(jsonBody))
	if err != nil {
		return entities.SpotifyPlaylist{}, err
	}

	return entities.SpotifyPlaylist{
		ID:   resp.ID,
		Name: resp.Name,
		URL:  resp.ExternalURLs.Spotify,
	}, nil
}

// AddToPlaylist appends any number of track URIs to the playlist, splitting
// them into requests of at most maxTracksPerAdd.
func (s *HTTPService) AddToPlaylist(ctx context.Context, playlistID string, uris []string) error {
	route := fmt.Sprintf("%s/playlists/%s/tracks", basePath, playlistID)

	for batch := range slices.Chunk(uris, maxTracksPerAdd) {
		jsonBody, err := json.Marshal(map[string]any{"uris": batch})
		if err != nil {
			return errorWrapper.Wrap(err, "error marshaling request body")
		}

		if _, err := doRequest[map[string]any](ctx, s, http.MethodPost, route, bytes.NewBuffer(jsonBody)); err != nil {
			return err
		}
	}

	return nil
}

// GetAlbumsTrackUris returns the track URIs of any number of albums, splitting
// them into requests of at most maxAlbumsPerGet.
func (s *HTTPService) GetAlbumsTrackUris(ctx context.Context, albums []string) ([]string, error) {
	allTrackURIs := []string{}

	for batch := range slices.Chunk(albums, maxAlbumsPerGet) {
		route := fmt.Sprintf("%s/albums?ids=%s", basePath, strings.Join(batch, ","))

		resp, err := doRequest[entities.SpotifyAlbumsResponse](ctx, s, http.MethodGet, route, nil)
		if err != nil {
			return nil, err
		}

		for _, album := range resp.Albums {
			for _, track := range album.Tracks.Items {
				allTrackURIs = append(allTrackURIs, track.URI)
			}
		}
	}

	return allTrackURIs, nil
}

func doRequest[T any](ctx context.Context, s *HTTPService, method, route string, body io.Reader) (*T, error) {
	req, err := http.NewRequestWithContext(ctx, method, route, body)
	if err != nil {
		return nil, errorWrapper.Wrap(ErrSpotifyAPI, err.Error())
	}

	req.Header.Set("Content-Type", "application/json")

	token, err := s.contextProvider.GetToken(ctx)
	if err != nil {
		return nil, errorWrapper.Wrap(ErrSpotifyUnauthorized, err.Error())
	}

	req.Header.Set("Authorization", "Bearer "+token.AccessToken)

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, errorWrapper.Wrap(ErrSpotifyAPI, err.Error())
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		return nil, ErrSpotifyUnauthorized
	}

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		bodyBytes, _ := io.ReadAll(resp.Body)
		errMsg := fmt.Sprintf("status: %d, body: %s", resp.StatusCode, string(bodyBytes))
		return nil, errorWrapper.Wrap(ErrSpotifyAPI, errMsg)
	}

	var result T
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, errorWrapper.Wrap(ErrSpotifyInvalidResponse, err.Error())
	}

	return &result, nil
}
