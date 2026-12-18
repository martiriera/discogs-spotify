package usecases

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/martiriera/discogs-spotify/internal/core/entities"
	"github.com/martiriera/discogs-spotify/internal/core/ports"
)

// matchFixture is a real Discogs release with the answers Spotify gave to
// the searches for it, recorded in testdata/album_matches.json.
type matchFixture struct {
	// Why says what makes the case hard.
	Why     string          `json:"why"`
	Title   string          `json:"title"`
	Artists []fixtureArtist `json:"artists"`
	// WantID is the Spotify album that matches, or empty when none should.
	WantID   string          `json:"want_id"`
	WantName string          `json:"want_name,omitempty"`
	Searches []fixtureSearch `json:"searches"`
}

type fixtureArtist struct {
	Name string `json:"name"`
	ANV  string `json:"anv,omitempty"`
}

type fixtureSearch struct {
	Artist   string         `json:"artist"`
	Title    string         `json:"title"`
	FreeText bool           `json:"free_text,omitempty"`
	Results  []fixtureAlbum `json:"results"`
}

type fixtureAlbum struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Artists []string `json:"artists"`
}

func (f *matchFixture) release() *entities.DiscogsRelease {
	release := &entities.DiscogsRelease{BasicInformation: entities.DiscogsBasicInformation{Title: f.Title}}
	for _, a := range f.Artists {
		release.BasicInformation.Artists = append(release.BasicInformation.Artists,
			entities.DiscogsArtist{Name: a.Name, ANV: a.ANV})
	}
	return release
}

// recordedSpotify answers searches with the recorded results, and with
// nothing for a search that wasn't recorded.
type recordedSpotify struct {
	ports.SpotifyPort
	searches []fixtureSearch
}

func (s *recordedSpotify) SearchAlbum(_ context.Context, album entities.Album) ([]entities.SpotifyAlbumItem, error) {
	for _, search := range s.searches {
		if search.Artist != album.Artist || search.Title != album.Title || search.FreeText != album.FreeText {
			continue
		}
		items := make([]entities.SpotifyAlbumItem, 0, len(search.Results))
		for _, r := range search.Results {
			item := entities.SpotifyAlbumItem{ID: r.ID, Name: r.Name}
			for _, name := range r.Artists {
				item.Artists = append(item.Artists, entities.SpotifyAlbumArtist{Name: name})
			}
			items = append(items, item)
		}
		return items, nil
	}
	return nil, nil
}

// TestFindSpotifyAlbumRealCases replays releases from a real collection that
// the matcher used to miss or get wrong (issue #14).
func TestFindSpotifyAlbumRealCases(t *testing.T) {
	data, err := os.ReadFile("testdata/album_matches.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []matchFixture
	if err := json.Unmarshal(data, &fixtures); err != nil {
		t.Fatal(err)
	}

	matched := 0
	for i := range fixtures {
		f := &fixtures[i]
		t.Run(f.Title, func(t *testing.T) {
			got, err := findSpotifyAlbum(context.Background(), &recordedSpotify{searches: f.Searches}, f.release())
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			switch {
			case f.WantID == "" && got != nil:
				t.Errorf("matched %q (%s), want no match: %s", got.Name, got.ID, f.Why)
			case f.WantID != "" && got == nil:
				t.Errorf("no match, want %q (%s): %s", f.WantName, f.WantID, f.Why)
			case f.WantID != "" && got.ID != f.WantID:
				t.Errorf("matched %q (%s), want %q (%s): %s", got.Name, got.ID, f.WantName, f.WantID, f.Why)
			default:
				matched++
			}
		})
	}
	t.Logf("%d/%d real cases right", matched, len(fixtures))
}
