package usecases

import (
	"context"

	"github.com/martiriera/discogs-spotify/internal/core/entities"
	"github.com/martiriera/discogs-spotify/internal/core/ports"
)

type DiscogsConvertToSpotify struct {
	spotifyService ports.SpotifyPort
}

func NewDiscogsConvertToSpotify(s ports.SpotifyPort) *DiscogsConvertToSpotify {
	return &DiscogsConvertToSpotify{spotifyService: s}
}

func (c *DiscogsConvertToSpotify) getSpotifyAlbumIDs(ctx context.Context, releases []entities.DiscogsRelease) ([]string, error) {
	albums, err := matchSpotifyAlbums(ctx, c.spotifyService, releases)
	if err != nil {
		return nil, err
	}

	ids := make([]string, 0, len(albums))
	for i := range albums {
		ids = append(ids, albums[i].ID)
	}
	return ids, nil
}
