package usecases

import (
	"context"
	stderrors "errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/pkg/errors"

	"github.com/martiriera/discogs-spotify/internal/core/entities"
	"github.com/martiriera/discogs-spotify/internal/core/ports"
)

const (
	spotifyAPIRateLimit = 200 * time.Millisecond
)

// matchSpotifyAlbums searches Spotify for every release and returns the albums
// that match it. Releases without a match are left out. Searches run
// concurrently, started at most once per spotifyAPIRateLimit. Any search error
// fails the whole call; the returned error wraps every search error, so
// errors.Is works on it. Result order is not guaranteed.
func matchSpotifyAlbums(
	ctx context.Context,
	spotifyService ports.SpotifyPort,
	releases []entities.DiscogsRelease,
) ([]entities.SpotifyAlbumItem, error) {
	type result struct {
		item *entities.SpotifyAlbumItem
		err  error
	}

	resultsChan := make(chan result, len(releases))
	var wg sync.WaitGroup
	ticker := time.NewTicker(spotifyAPIRateLimit)
	defer ticker.Stop()

	for i := range releases {
		album := getAlbumFromRelease(&releases[i])
		select {
		case <-ctx.Done():
			wg.Wait() // in-flight searches still use ctx; don't return before they finish
			return nil, ctx.Err()
		case <-ticker.C:
			wg.Add(1)
			go func(album entities.Album) {
				defer wg.Done()
				items, err := spotifyService.SearchAlbum(ctx, album)
				if err != nil {
					resultsChan <- result{err: errors.Wrap(err, "searching album")}
					return
				}
				resultsChan <- result{item: matchAlbum(album, items)}
			}(album)
		}
	}

	go func() {
		wg.Wait()
		close(resultsChan)
	}()

	var items []entities.SpotifyAlbumItem
	var errs []error
	for r := range resultsChan {
		switch {
		case r.err != nil:
			errs = append(errs, r.err)
		case r.item != nil:
			items = append(items, *r.item)
		}
	}

	if len(errs) > 0 {
		return nil, fmt.Errorf("encountered errors during spotify search: %w", stderrors.Join(errs...))
	}

	return items, nil
}

func getAlbumFromRelease(release *entities.DiscogsRelease) entities.Album {
	// TODO: Move this logic to domain
	// David Bowie Hunky Dory = A Pedir De Boca = A Pedir De Boca
	artistName := release.BasicInformation.Artists[0].Name
	artistName = strings.TrimSpace(strings.Split(artistName, " (")[0])

	titleName := release.BasicInformation.Title
	titleName = strings.TrimSpace(strings.Split(titleName, " (")[0])

	album := entities.Album{
		Artist: artistName,
		Title:  titleName,
		Year:   release.BasicInformation.Year,
	}
	return album
}

// matchAlbum compares album name and artist from Discogs with Spotify to discard
// unrelated albums. It returns nil when no candidate matches.
func matchAlbum(album entities.Album, spotifyAlbums []entities.SpotifyAlbumItem) *entities.SpotifyAlbumItem {
	inputArtist := normalizeName(album.Artist)
	inputAlbumName := normalizeName(album.Title)

	// Case 1: Exact artist and album name match
	for i := range spotifyAlbums {
		spotifyAlbum := &spotifyAlbums[i]
		normalizedSpotifyAlbumName := normalizeName(spotifyAlbum.Name)

		for _, artist := range spotifyAlbum.Artists {
			normalizedSpotifyArtist := normalizeName(artist.Name)

			if strings.EqualFold(normalizedSpotifyArtist, inputArtist) &&
				strings.EqualFold(normalizedSpotifyAlbumName, inputAlbumName) {
				return spotifyAlbum
			}
		}
	}

	// Case 2: Artist match and at least one word album name match
	for i := range spotifyAlbums {
		spotifyAlbum := &spotifyAlbums[i]
		normalizedSpotifyAlbumName := normalizeName(spotifyAlbum.Name)

		for _, artist := range spotifyAlbum.Artists {
			normalizedSpotifyArtist := normalizeName(artist.Name)

			if strings.EqualFold(normalizedSpotifyArtist, inputArtist) {
				inputWords := strings.Fields(inputAlbumName)
				spotifyWords := strings.Fields(normalizedSpotifyAlbumName)

				for _, inputWord := range inputWords {
					for _, spotifyWord := range spotifyWords {
						if strings.EqualFold(inputWord, spotifyWord) && len(inputWord) > 1 {
							return spotifyAlbum
						}
					}
				}
			}
		}
	}

	// Case 3: All other cases are considered not OK
	return nil
}

// normalizeName removes common suffixes and normalizes the artist name
func normalizeName(name string) string {
	name = strings.ToLower(name)
	name = strings.Split(name, "(")[0]
	name = strings.TrimSpace(name)
	return name
}
