package usecases

import (
	"context"

	"github.com/pkg/errors"

	"github.com/martiriera/discogs-spotify/internal/core/entities"
	"github.com/martiriera/discogs-spotify/internal/core/ports"
)

type SpotifyCreatePlaylist struct {
	spotifyService ports.SpotifyPort
}

func NewSpotifyCreatePlaylist(spotifyService ports.SpotifyPort) *SpotifyCreatePlaylist {
	return &SpotifyCreatePlaylist{
		spotifyService: spotifyService,
	}
}

// Create builds a private playlist with every track of the given albums.
// It holds no state between calls, so one instance is safe to share across requests.
func (u *SpotifyCreatePlaylist) Create(
	ctx context.Context,
	name, description string,
	albumIDs []string,
) (*entities.SpotifyPlaylist, error) {
	trackUris, err := u.spotifyService.GetAlbumsTrackUris(ctx, albumIDs)
	if err != nil {
		return nil, errors.Wrap(err, "error getting album track uris")
	}
	playlist, err := u.spotifyService.CreatePlaylist(ctx, name, description)
	if err != nil {
		return nil, errors.Wrap(err, "error creating playlist")
	}
	err = u.spotifyService.AddToPlaylist(ctx, playlist.ID, trackUris)
	if err != nil {
		return nil, errors.Wrap(err, "error adding to playlist")
	}
	return &playlist, nil
}
