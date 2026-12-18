//go:build liveeval

package usecases

// Measurement harness for album matching (issue #14). It runs real Discogs
// releases through the real Spotify search and reports how many match. It
// needs SPOTIFY_CLIENT_ID, SPOTIFY_CLIENT_SECRET and DISCOGS_TOKEN in .env.
//
// Spotify search responses are cached in EVAL_DIR/spotify_cache.json, so
// re-running or comparing strategies repeats no request. Releases are read
// from EVAL_DIR/collection.json and EVAL_DIR/wants.json; when those are
// missing, set EVAL_DISCOGS_USER to download them. Each run writes one line
// per release to EVAL_DIR/result_<strategy>.jsonl, to diff runs with.
//
//	EVAL_DIR=/tmp/eval EVAL_DISCOGS_USER=someone EVAL_STRATEGY=current \
//	  go test -tags liveeval -run TestLiveEval -v ./internal/usecases
//
// EVAL_STRATEGY is a key of evalStrategies: "current" is the code as it is,
// "baseline" the matcher before #14. The other strategies run parts of the
// search plan and need EVAL_RAW=quoted|old and EVAL_LIMIT to set the query
// style and result limit.
//
// TestRecordFixture regenerates testdata/album_matches.json from
// EVAL_DIR/fixture_cases.json (release_id, want_id, why) when EVAL_RECORD is
// set: re-record after changing the search plan.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/joho/godotenv"

	httpClient "github.com/martiriera/discogs-spotify/internal/adapters/client"
	"github.com/martiriera/discogs-spotify/internal/adapters/discogs"
	"github.com/martiriera/discogs-spotify/internal/adapters/spotify"
	"github.com/martiriera/discogs-spotify/internal/core/entities"
	"github.com/martiriera/discogs-spotify/internal/core/ports"
)

type cachingClient struct {
	mu       sync.Mutex
	base     httpClient.HTTPClient
	cache    map[string]string
	path     string
	requests int
	lastReq  time.Time
}

func (c *cachingClient) Do(req *http.Request) (*http.Response, error) {
	key := req.Method + " " + req.URL.String()
	cacheable := req.Method == http.MethodGet && strings.Contains(req.URL.Path, "/search")
	c.mu.Lock()
	if body, ok := c.cache[key]; ok && cacheable {
		c.mu.Unlock()
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
	if wait := 150*time.Millisecond - time.Since(c.lastReq); wait > 0 {
		time.Sleep(wait)
	}
	c.lastReq = time.Now()
	c.mu.Unlock()

	resp, err := c.base.Do(req)
	if err != nil || !cacheable {
		return resp, err
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(body))
	if resp.StatusCode == http.StatusOK {
		c.mu.Lock()
		c.cache[key] = string(body)
		c.requests++
		c.mu.Unlock()
	}
	return resp, nil
}

func (c *cachingClient) save() {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, _ := json.Marshal(c.cache)
	_ = os.WriteFile(c.path, b, 0o600)
}

// countingService counts SearchAlbum calls per release.
type countingService struct {
	ports.SpotifyPort
	calls int
}

func (s *countingService) SearchAlbum(ctx context.Context, a entities.Album) ([]entities.SpotifyAlbumItem, error) {
	s.calls++
	return s.SpotifyPort.SearchAlbum(ctx, a)
}

type evalStrategy func(ctx context.Context, svc ports.SpotifyPort, r *entities.DiscogsRelease) (*entities.SpotifyAlbumItem, error)

// rawSearch searches with a query style and limit of its own, to measure the
// adapter's choices one at a time.
type rawSearch struct {
	ports.SpotifyPort
	client httpClient.HTTPClient
	tokens *spotify.ClientCredentialsProvider
	quoted bool
	limit  int
}

func (s *rawSearch) SearchAlbum(ctx context.Context, a entities.Album) ([]entities.SpotifyAlbumItem, error) {
	q := "album:" + a.Title + " artist:" + a.Artist
	switch {
	case a.FreeText:
		q = strings.TrimSpace(a.Artist + " " + a.Title)
	case s.quoted:
		clean := strings.NewReplacer(`"`, "", "'", "", "’", "", "‘", "").Replace
		q = `album:"` + clean(a.Title) + `"`
		if a.Artist != "" {
			q += ` artist:"` + clean(a.Artist) + `"`
		}
	}
	route := fmt.Sprintf("https://api.spotify.com/v1/search?q=%s&type=album&limit=%d", url.QueryEscape(q), s.limit)
	if s.quoted || a.FreeText {
		params := url.Values{}
		params.Set("q", q)
		params.Set("type", "album")
		params.Set("limit", fmt.Sprint(s.limit))
		route = "https://api.spotify.com/v1/search?" + params.Encode()
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, route, http.NoBody)
	tok, err := s.tokens.Token(ctx)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	var body entities.SpotifySearchResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	return body.Albums.Items, nil
}

// oldAlbum is the query the matcher used before issue #14.
func oldAlbum(r *entities.DiscogsRelease) entities.Album {
	artist := strings.TrimSpace(strings.Split(r.BasicInformation.Artists[0].Name, " (")[0])
	title := strings.TrimSpace(strings.Split(r.BasicInformation.Title, " (")[0])
	return entities.Album{Artist: artist, Title: title}
}

// planned runs part of the search plan: 1 = first strict search only,
// 2 = strict searches (with the alternative title), 3 = everything.
func planned(steps int) evalStrategy {
	return func(ctx context.Context, svc ports.SpotifyPort, r *entities.DiscogsRelease) (*entities.SpotifyAlbumItem, error) {
		names := namesOf(r)
		for i, q := range names.searchPlan() {
			if (steps == 1 && i > 0) || (steps == 2 && q.FreeText) {
				break
			}
			items, err := svc.SearchAlbum(ctx, q)
			if err != nil {
				return nil, err
			}
			if m := matchAlbum(&names, items); m != nil {
				return m, nil
			}
		}
		return nil, nil
	}
}

// oldMatchAlbum is the matcher before issue #14.
func oldMatchAlbum(album entities.Album, spotifyAlbums []entities.SpotifyAlbumItem) *entities.SpotifyAlbumItem {
	norm := func(s string) string { return strings.TrimSpace(strings.Split(strings.ToLower(s), "(")[0]) }
	inArtist, inTitle := norm(album.Artist), norm(album.Title)
	for i := range spotifyAlbums {
		for _, a := range spotifyAlbums[i].Artists {
			if norm(a.Name) == inArtist && norm(spotifyAlbums[i].Name) == inTitle {
				return &spotifyAlbums[i]
			}
		}
	}
	for i := range spotifyAlbums {
		for _, a := range spotifyAlbums[i].Artists {
			if norm(a.Name) != inArtist {
				continue
			}
			for _, w := range strings.Fields(inTitle) {
				for _, sw := range strings.Fields(norm(spotifyAlbums[i].Name)) {
					if w == sw && len(w) > 1 {
						return &spotifyAlbums[i]
					}
				}
			}
		}
	}
	return nil
}

var evalStrategies = map[string]evalStrategy{
	"baseline": func(ctx context.Context, svc ports.SpotifyPort, r *entities.DiscogsRelease) (*entities.SpotifyAlbumItem, error) {
		album := oldAlbum(r)
		items, err := svc.SearchAlbum(ctx, album)
		if err != nil {
			return nil, err
		}
		return oldMatchAlbum(album, items), nil
	},
	"current": func(ctx context.Context, svc ports.SpotifyPort, r *entities.DiscogsRelease) (*entities.SpotifyAlbumItem, error) {
		return findSpotifyAlbum(ctx, svc, r)
	},
	// Old query, new matcher.
	"oldquery-newmatcher": func(ctx context.Context, svc ports.SpotifyPort, r *entities.DiscogsRelease) (*entities.SpotifyAlbumItem, error) {
		items, err := svc.SearchAlbum(ctx, oldAlbum(r))
		if err != nil {
			return nil, err
		}
		names := namesOf(r)
		return matchAlbum(&names, items), nil
	},
	"quoted-strict":     planned(1),
	"quoted-strict-alt": planned(2),
	"quoted-all":        planned(3),
}

type evalRow struct {
	Source      string `json:"source"`
	ReleaseID   int    `json:"release_id"`
	Artist      string `json:"artist"`
	Title       string `json:"title"`
	Year        int    `json:"year"`
	Searches    int    `json:"searches"`
	MatchID     string `json:"match_id,omitempty"`
	MatchName   string `json:"match_name,omitempty"`
	MatchArtist string `json:"match_artist,omitempty"`
	Err         string `json:"err,omitempty"`
	Tier        int    `json:"tier,omitempty"`
	Step        string `json:"step,omitempty"`
}

// downloadReleases writes the collection and wantlist of EVAL_DISCOGS_USER to
// dir, unless they are already there.
func downloadReleases(t *testing.T, dir string) {
	t.Helper()
	sources := map[string]func(context.Context, string) ([]entities.DiscogsRelease, error){}
	client := httpClient.NewHTTPClientFactory().CreateDiscogsClient(10*time.Second, 3, time.Second, os.Getenv("DISCOGS_TOKEN"))
	service := discogs.NewHTTPService(client)
	sources["collection"] = service.GetCollectionReleases
	sources["wants"] = service.GetWantlistReleases

	for source, get := range sources {
		path := filepath.Join(dir, source+".json")
		if _, err := os.Stat(path); err == nil {
			continue
		}
		user := os.Getenv("EVAL_DISCOGS_USER")
		if user == "" {
			t.Fatalf("%s is missing: set EVAL_DISCOGS_USER to download it", path)
		}
		releases, err := get(context.Background(), user)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(releases)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLiveEval(t *testing.T) {
	dir := os.Getenv("EVAL_DIR")
	name := os.Getenv("EVAL_STRATEGY")
	strategy, ok := evalStrategies[name]
	if dir == "" || !ok {
		t.Skip("set EVAL_DIR and EVAL_STRATEGY")
	}
	_ = godotenv.Load("../../.env")
	downloadReleases(t, dir)

	cc := &cachingClient{
		base:  httpClient.NewHTTPClientFactory().CreateSpotifyClient(10*time.Second, 3, time.Second),
		cache: map[string]string{},
		path:  filepath.Join(dir, "spotify_cache.json"),
	}
	if b, err := os.ReadFile(cc.path); err == nil {
		_ = json.Unmarshal(b, &cc.cache)
	}
	defer cc.save()

	tokens := spotify.NewClientCredentialsProvider(os.Getenv("SPOTIFY_CLIENT_ID"), os.Getenv("SPOTIFY_CLIENT_SECRET"), cc)
	var svc ports.SpotifyPort = spotify.NewHTTPService(cc, spotify.NewWorkerContextProvider(tokens))
	if os.Getenv("EVAL_RAW") != "" {
		limit, _ := strconv.Atoi(os.Getenv("EVAL_LIMIT"))
		svc = &rawSearch{client: cc, tokens: tokens, quoted: os.Getenv("EVAL_RAW") == "quoted", limit: limit}
	}

	out, err := os.Create(filepath.Join(dir, "result_"+name+os.Getenv("EVAL_RAW")+os.Getenv("EVAL_LIMIT")+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	w := bufio.NewWriter(out)
	defer w.Flush()

	ctx := context.Background()
	total, matched, searches := 0, 0, 0
	for _, source := range []string{"collection", "wants"} {
		b, err := os.ReadFile(filepath.Join(dir, source+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var releases []entities.DiscogsRelease
		if err := json.Unmarshal(b, &releases); err != nil {
			t.Fatal(err)
		}
		for i := range releases {
			r := &releases[i]
			cs := &countingService{SpotifyPort: svc}
			item, err := strategy(ctx, cs, r)
			row := evalRow{
				Source: source, ReleaseID: r.BasicInformation.ID, Title: r.BasicInformation.Title,
				Year: r.BasicInformation.Year, Searches: cs.calls,
			}
			var names []string
			for _, a := range r.BasicInformation.Artists {
				names = append(names, a.Name)
			}
			row.Artist = strings.Join(names, " / ")
			if err != nil {
				row.Err = err.Error()
			}
			if item != nil {
				matched++
				row.MatchID, row.MatchName = item.ID, item.Name
				names := namesOf(r)
				row.Tier = int(names.compareTitle(item.Name).level)
				plan := names.searchPlan()
				switch {
				case cs.calls == 0 || cs.calls > len(plan):
				case cs.calls == 1:
					row.Step = "strict"
				case plan[cs.calls-1].FreeText:
					row.Step = "freetext"
				case plan[cs.calls-1].Artist != plan[0].Artist:
					row.Step = "anv"
				default:
					row.Step = "alt-title"
				}
				if len(item.Artists) > 0 {
					row.MatchArtist = item.Artists[0].Name
				}
			}
			total++
			searches += cs.calls
			line, _ := json.Marshal(row)
			fmt.Fprintln(w, string(line))
			if total%100 == 0 {
				cc.save()
			}
		}
	}
	t.Logf("strategy=%s matched=%d/%d (%.1f%%) searches=%d (%.2f/release) new_requests=%d",
		name, matched, total, 100*float64(matched)/float64(total), searches, float64(searches)/float64(total), cc.requests)
}

// TestRecordFixture writes testdata/album_matches.json: for each case in
// EVAL_DIR/fixture_cases.json, the release and Spotify's answer to every search
// of its plan.
func TestRecordFixture(t *testing.T) {
	dir := os.Getenv("EVAL_DIR")
	if dir == "" || os.Getenv("EVAL_RECORD") == "" {
		t.Skip("set EVAL_DIR and EVAL_RECORD")
	}
	_ = godotenv.Load("../../.env")
	cc := &cachingClient{
		base:  httpClient.NewHTTPClientFactory().CreateSpotifyClient(10*time.Second, 3, time.Second),
		cache: map[string]string{},
		path:  filepath.Join(dir, "spotify_cache.json"),
	}
	if b, err := os.ReadFile(cc.path); err == nil {
		_ = json.Unmarshal(b, &cc.cache)
	}
	defer cc.save()
	tokens := spotify.NewClientCredentialsProvider(os.Getenv("SPOTIFY_CLIENT_ID"), os.Getenv("SPOTIFY_CLIENT_SECRET"), cc)
	svc := spotify.NewHTTPService(cc, spotify.NewWorkerContextProvider(tokens))

	releases := map[int]entities.DiscogsRelease{}
	for _, source := range []string{"collection", "wants"} {
		b, _ := os.ReadFile(filepath.Join(dir, source+".json"))
		var rs []entities.DiscogsRelease
		_ = json.Unmarshal(b, &rs)
		for _, r := range rs {
			releases[r.BasicInformation.ID] = r
		}
	}
	var cases []struct {
		ReleaseID int    `json:"release_id"`
		WantID    string `json:"want_id"`
		Why       string `json:"why"`
	}
	b, _ := os.ReadFile(filepath.Join(dir, "fixture_cases.json"))
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}

	var out []matchFixture
	for _, c := range cases {
		r := releases[c.ReleaseID]
		f := matchFixture{Why: c.Why, Title: r.BasicInformation.Title, WantID: c.WantID}
		for _, a := range r.BasicInformation.Artists {
			f.Artists = append(f.Artists, fixtureArtist{Name: a.Name, ANV: a.ANV})
		}
		names := namesOf(&r)
		found := c.WantID == ""
		for _, q := range names.searchPlan() {
			items, err := svc.SearchAlbum(context.Background(), q)
			if err != nil {
				t.Fatal(err)
			}
			s := fixtureSearch{Artist: q.Artist, Title: q.Title, FreeText: q.FreeText}
			for _, it := range items {
				fa := fixtureAlbum{ID: it.ID, Name: it.Name}
				for _, ar := range it.Artists {
					fa.Artists = append(fa.Artists, ar.Name)
				}
				s.Results = append(s.Results, fa)
				found = found || it.ID == c.WantID
			}
			f.Searches = append(f.Searches, s)
		}
		if !found {
			t.Errorf("%s: want %s is in no recorded search", f.Title, c.WantID)
		}
		f.WantName = ""
		for _, s := range f.Searches {
			for _, a := range s.Results {
				if a.ID == c.WantID {
					f.WantName = a.Name
				}
			}
		}
		out = append(out, f)
	}
	data, _ := json.MarshalIndent(out, "", "  ")
	if err := os.WriteFile("testdata/album_matches.json", append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}
