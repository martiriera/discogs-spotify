package usecases

import (
	"context"
	stderrors "errors"
	"fmt"
	"log"
	"slices"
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
		release := &releases[i]
		select {
		case <-ctx.Done():
			wg.Wait() // in-flight searches still use ctx; don't return before they finish
			return nil, ctx.Err()
		case <-ticker.C:
			wg.Add(1)
			go func() {
				defer wg.Done()
				item, err := findSpotifyAlbum(ctx, spotifyService, release)
				resultsChan <- result{item: item, err: err}
			}()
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

// findSpotifyAlbum searches Spotify for one release and returns the album that
// matches it, or nil when none does. It tries the queries of searchPlan in
// order and stops at the first match, so most releases cost one request.
func findSpotifyAlbum(
	ctx context.Context,
	spotifyService ports.SpotifyPort,
	release *entities.DiscogsRelease,
) (*entities.SpotifyAlbumItem, error) {
	names := namesOf(release)
	for _, query := range names.searchPlan() {
		items, err := spotifyService.SearchAlbum(ctx, query)
		if err != nil {
			return nil, errors.Wrap(err, "searching album")
		}
		if item := matchAlbum(&names, items); item != nil {
			return item, nil
		}
	}
	log.Printf("no spotify album matches %q by %q", release.BasicInformation.Title, names.queryArtist)
	return nil, nil
}

// searchPlan lists the searches to try for a release: the title with the
// album and artist filters, then an alternative title (the other side of
// "Deseo = Desire", or the A-side of a single), then the artist as this
// release credits it ("Sisa" for Jaume Sisa), then artist and title as free
// text, which finds names that the filters miss.
func (n *releaseNames) searchPlan() []entities.Album {
	if len(n.titles) == 0 || (n.queryArtist == "" && !n.various) {
		return nil
	}
	plan := []entities.Album{{Artist: n.queryArtist, Title: n.titles[0]}}
	for _, title := range n.titles[1:] {
		// "Francis Trouble (Vol. 1)" only extends "Francis Trouble"; the strict
		// search for the shorter title already finds it.
		if !strings.HasPrefix(fold(title), fold(n.titles[0])) {
			plan = append(plan, entities.Album{Artist: n.queryArtist, Title: title})
			break
		}
	}
	if n.queryANV != "" {
		plan = append(plan, entities.Album{Artist: n.queryANV, Title: n.titles[0]})
	}
	return append(plan, entities.Album{Artist: n.queryArtist, Title: n.titles[0], FreeText: true})
}

// matchAlbum returns the Spotify album by the release's artist whose title is
// most like the release's, or nil when none is alike enough. Titles are, from
// most to least alike: the same name, the same name but for a version suffix,
// one side of a "Flame / Spectrum" name, and a name sharing most words, the
// larger the share the better. Ties go to the album Spotify ranked first.
func matchAlbum(names *releaseNames, spotifyAlbums []entities.SpotifyAlbumItem) *entities.SpotifyAlbumItem {
	var best *entities.SpotifyAlbumItem
	bestMatch := titleMatch{}
	for i := range spotifyAlbums {
		album := &spotifyAlbums[i]
		if !names.hasArtistOf(album) {
			continue
		}
		if match := names.compareTitle(album.Name); match.betterThan(bestMatch) {
			best, bestMatch = album, match
		}
	}
	return best
}

func (n *releaseNames) hasArtistOf(album *entities.SpotifyAlbumItem) bool {
	for _, artist := range album.Artists {
		key := foldArtist(artist.Name)
		if n.artistKeys[key] || (n.various && key == variousArtists) {
			return true
		}
	}
	return false
}

type titleLevel int

const (
	titleDifferent titleLevel = iota
	titleClose
	titleSide
	titleBase
	titleExact
)

// titleMatch says how alike two titles are. shared ranks close titles: the
// share of the longer title's words that the shorter one holds.
type titleMatch struct {
	level  titleLevel
	shared float64
}

func (m titleMatch) betterThan(other titleMatch) bool {
	return m.level > other.level || (m.level == other.level && m.shared > other.shared)
}

// minSharedWords is the share of the longer title's words that the shorter
// one must exceed for the two to be close. At exactly half, "Three Of A Kind"
// would match another compilation named "Three of a Kind: Hank Locklin,
// Sonny James, Webb Pierce".
const minSharedWords = 0.5

func (n *releaseNames) compareTitle(spotifyName string) titleMatch {
	spotify := spotifyTitleOf(spotifyName)
	switch {
	case slices.Contains(n.titleKeys, spotify.full):
		return titleMatch{level: titleExact}
	case slices.Contains(n.titleKeys, spotify.base):
		return titleMatch{level: titleBase}
	case slices.ContainsFunc(spotify.sides, func(side string) bool { return slices.Contains(n.titleKeys, side) }):
		return titleMatch{level: titleSide}
	case n.various:
		// Compilations share generic titles too often to accept a partial one.
		return titleMatch{}
	}
	best := 0.0
	for _, key := range n.titleKeys {
		best = max(best, n.sharedWords(key, spotify.full), n.sharedWords(key, spotify.versionless))
	}
	if best > minSharedWords {
		return titleMatch{level: titleClose, shared: best}
	}
	return titleMatch{}
}

// sharedWords returns the share of the longer title's words that the shorter
// title holds, artist names left out, or 0 unless the shorter title's words
// are all in the longer one. A word may be abbreviated ("St" for "Street").
// "New Sounds Of Freedom" shares 4/5 with "King Jammy Presents New Sounds Of
// Freedom"; "Chet" shares nothing with "Chet Baker Sings", whose other words
// are the artist's.
func (n *releaseNames) sharedWords(a, b string) float64 {
	wordsA, wordsB := n.titleWords(a), n.titleWords(b)
	if len(wordsA) == 0 || len(wordsB) == 0 {
		return 0
	}
	if len(wordsA) > len(wordsB) {
		wordsA, wordsB = wordsB, wordsA
	}
	for _, w := range wordsA {
		if !slices.ContainsFunc(wordsB, func(other string) bool { return strings.HasPrefix(other, w) }) {
			return 0
		}
	}
	return float64(len(wordsA)) / float64(len(wordsB))
}

// titleWords lists the distinct words of a folded title that aren't part of
// the artist's name.
func (n *releaseNames) titleWords(s string) []string {
	var words []string
	for _, w := range strings.Fields(s) {
		if !n.artistWords[w] {
			words = appendUnique(words, w)
		}
	}
	return words
}
