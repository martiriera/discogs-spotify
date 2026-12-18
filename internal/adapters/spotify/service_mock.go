package spotify

import (
	"context"
	"sync"
	"time"

	"github.com/martiriera/discogs-spotify/internal/core/entities"
)

const (
	mockPlaylistID  = "6rqhFgbbKwnb9MLmUQDhG6"
	mockPlaylistURL = "https://open.spotify.com/playlist/" + mockPlaylistID
)

// ServiceMock is safe for concurrent use: the matcher searches from several
// goroutines at once.
type ServiceMock struct {
	mu sync.Mutex

	SearchAlbumResponses [][]entities.SpotifyAlbumItem
	CalledCount          int
	SleepMillis          int
	AddToPlaylistCalls   [][]string
	CreatePlaylistCalls  int
}

func (m *ServiceMock) SearchAlbum(_ context.Context, _ entities.Album) ([]entities.SpotifyAlbumItem, error) {
	m.mu.Lock()
	if m.CalledCount >= len(m.SearchAlbumResponses) {
		m.mu.Unlock()
		return []entities.SpotifyAlbumItem{}, nil
	}
	response := m.SearchAlbumResponses[m.CalledCount]
	m.CalledCount++
	m.mu.Unlock()

	if m.SleepMillis > 0 {
		time.Sleep(time.Duration(m.SleepMillis) * time.Millisecond)
	}
	return response, nil
}

func (*ServiceMock) GetUserID(_ context.Context) (string, error) {
	return "wizzler", nil
}

func (m *ServiceMock) CreatePlaylist(_ context.Context, _, _ string) (entities.SpotifyPlaylist, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.CreatePlaylistCalls++
	return entities.SpotifyPlaylist{ID: mockPlaylistID, URL: mockPlaylistURL}, nil
}

func (m *ServiceMock) AddToPlaylist(_ context.Context, _ string, uris []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.CalledCount++
	m.AddToPlaylistCalls = append(m.AddToPlaylistCalls, uris)
	return nil
}

func (*ServiceMock) GetAlbumsTrackUris(_ context.Context, _ []string) ([]string, error) {
	return []string{"spotify:track:1", "spotify:track:2"}, nil
}
