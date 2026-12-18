package usecases

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/martiriera/discogs-spotify/internal/core/entities"
)

const (
	variousArtists = "various artists"
	unknownArtist  = "unknown artist"
)

// discogsDisambiguation matches the number Discogs appends to artists that
// share a name, as in "Nirvana (2)".
var discogsDisambiguation = regexp.MustCompile(`\s*\(\d+\)$`)

// artistJoins split an artist credited as a group, such as "Toquinho & Vinicius",
// into the people Spotify may credit one by one. They are matched on folded
// names, so "&" is already "and".
var artistJoins = []string{" and ", " with ", " featuring ", " feat ", " y ", " e ", " con "}

// releaseNames holds the ways a Discogs release may be named on Spotify.
type releaseNames struct {
	// queryArtist is the artist to search for. Empty for compilations.
	queryArtist string
	// queryANV is how this release credits queryArtist, when that differs:
	// Jaume Sisa's albums are by "Sisa" on Spotify too.
	queryANV string
	// titles are the title forms to search for, most likely first.
	titles []string
	// artistKeys are folded artist names that count as the same artist.
	artistKeys map[string]bool
	// artistWords are the words of artistKeys, ignored when comparing titles
	// word by word ("III" is "Enemic Interior III" by Enemic Interior).
	artistWords map[string]bool
	// titleKeys are folded title forms that count as the same title.
	titleKeys []string
	various   bool
}

func namesOf(release *entities.DiscogsRelease) releaseNames {
	info := release.BasicInformation
	names := releaseNames{artistKeys: map[string]bool{}, artistWords: map[string]bool{}}

	for i, artist := range info.Artists {
		name := discogsDisambiguation.ReplaceAllString(strings.TrimSpace(artist.Name), "")
		if i == 0 {
			names.queryArtist = name
			if anv := strings.TrimSpace(artist.ANV); foldArtist(anv) != foldArtist(name) {
				names.queryANV = anv
			}
		}
		for _, n := range []string{name, artist.ANV} {
			names.addArtist(n)
		}
	}
	switch {
	case names.artistKeys["various"]:
		names.various = true
		names.queryArtist, names.queryANV = "", ""
	case names.artistKeys[unknownArtist]:
		names.queryArtist, names.queryANV = "", ""
	}

	names.titles = titleForms(info.Title)
	for _, t := range names.titles {
		names.titleKeys = appendUnique(names.titleKeys, fold(t))
	}
	return names
}

func (n *releaseNames) addArtist(name string) {
	key := foldArtist(name)
	if key == "" {
		return
	}
	n.artistKeys[key] = true
	parts := []string{key}
	for _, join := range artistJoins {
		var split []string
		for _, p := range parts {
			split = append(split, strings.Split(p, join)...)
		}
		parts = split
	}
	for _, p := range parts {
		if p = foldArtist(p); p != "" {
			n.artistKeys[p] = true
		}
	}
	for _, w := range strings.Fields(fold(name)) {
		n.artistWords[w] = true
	}
}

// titleForms lists the ways a Discogs title may appear on Spotify, most
// likely first: "Deseo = Desire" is either part, "Black Is Black / I Want A
// Name" is a single named after its A-side, and "(Remastered)" may be missing.
func titleForms(title string) []string {
	title = cleanTitle(title)
	var forms []string
	for _, part := range strings.Split(title, " = ") {
		part = strings.TrimSpace(part)
		// A translation may also be quoted: New Values "Nuevos Valores".
		if outside, quoted, ok := splitQuoted(part); ok {
			forms = appendUnique(forms, outside, quoted)
		}
		aSide, _, _ := strings.Cut(part, " / ")
		forms = appendUnique(forms, cutSuffix(part), part, cutSuffix(aSide), aSide)
	}
	return slices.DeleteFunc(forms, func(s string) bool { return strings.TrimSpace(s) == "" })
}

// splitQuoted splits `New Values "Nuevos Valores"` into its unquoted and its
// quoted text. ok is false unless the title has both.
func splitQuoted(title string) (outside, quoted string, ok bool) {
	before, rest, found := strings.Cut(title, `"`)
	if !found {
		return "", "", false
	}
	quoted, after, found := strings.Cut(rest, `"`)
	outside = strings.TrimSpace(before + " " + after)
	quoted = strings.TrimSpace(quoted)
	return outside, quoted, found && outside != "" && quoted != ""
}

// spotifyTitle holds the folded forms of a Spotify album name.
type spotifyTitle struct {
	// full is the whole name.
	full string
	// base drops a suffix such as " (Remastered 2017)" or " - Deluxe
	// Edition". A ": subtitle" is kept: "Blur: The Best Of" is not "Blur".
	base string
	// versionless drops a " (...)" or " [...]" suffix, and a " - ..." suffix
	// only when it names a version: "Rated R - Deluxe Edition" is "Rated R",
	// but "Gaîté parisienne - Ibert: Divertissement" is another record.
	versionless string
	// sides are each side of a name like "Flame / Spectrum" or "Scrolling
	// Down B/W Vegetating".
	sides []string
}

// versionInfo matches the " - ..." suffixes Spotify gives versions of an album.
var versionInfo = regexp.MustCompile(
	`(?i)remaster|deluxe|edition|version|expanded|anniversary|bonus|reissue|mono|stereo|live|mix`)

func spotifyTitleOf(name string) spotifyTitle {
	trimmed, _, _ := strings.Cut(name, " (")
	trimmed, _, _ = strings.Cut(trimmed, " [")
	base, suffix, hasSuffix := strings.Cut(trimmed, " - ")
	versionless := trimmed
	if hasSuffix && versionInfo.MatchString(suffix) {
		versionless = base
	}

	t := spotifyTitle{full: fold(name), base: fold(base), versionless: fold(versionless)}
	base = strings.ReplaceAll(strings.ReplaceAll(base, " B/W ", "/"), " b/w ", "/")
	if sides := strings.Split(base, "/"); len(sides) > 1 {
		for _, side := range sides {
			t.sides = appendUnique(t.sides, fold(side))
		}
	}
	return t
}

// cleanTitle removes invisible characters, the ellipses that open or close
// some Discogs titles ("..... Save The Tiger") and repeated spaces.
func cleanTitle(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	return strings.Trim(s, ". …")
}

func cutSuffix(s string) string {
	before, _, _ := strings.Cut(s, " (")
	return strings.TrimSpace(before)
}

// fold reduces a name to lowercase words without accents or punctuation, so
// "Ha!-Ha!-Ha!" is "ha ha ha", "Delírios" is "delirios" and "&" is "and".
func fold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		case r == '&' || r == '+':
			b.WriteString(" and ")
		case strings.ContainsRune("'’‘`´", r):
		default:
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// leadingArticles are dropped from artist names, which Discogs and Spotify
// don't always agree on: "Os Novos Baianos" is "Novos Baianos" on Spotify.
var leadingArticles = []string{"the ", "los ", "las ", "els ", "les ", "os ", "as ", "el ", "la ", "le "}

// foldArtist is fold that also ignores a leading article.
func foldArtist(s string) string {
	s = fold(s)
	for _, article := range leadingArticles {
		if rest, ok := strings.CutPrefix(s, article); ok {
			return rest
		}
	}
	return s
}

func appendUnique(list []string, items ...string) []string {
	for _, item := range items {
		if !slices.Contains(list, item) {
			list = append(list, item)
		}
	}
	return list
}
