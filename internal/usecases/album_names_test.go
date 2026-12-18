package usecases

import (
	"reflect"
	"testing"

	"github.com/martiriera/discogs-spotify/internal/core/entities"
)

const (
	francisTrouble = "Francis Trouble"
	hammond        = "Albert Hammond Jr."
	deseo          = "Deseo"
	dylan          = "Bob Dylan"
	blackIslands   = "Black Islands"
	galeta         = "Galeta Galàctica"
	jaumeSisa      = "Jaume Sisa"
)

func TestFold(t *testing.T) {
	tcs := map[string]string{
		"Ha!-Ha!-Ha!":            "ha ha ha",
		"Delírios, Delícias":     "delirios delicias",
		"Isn’t Anything":         "isnt anything",
		"Sly & The Family Stone": "sly and the family stone",
		"Coffee + TV":            "coffee and tv",
		"  Vol.1  ":              "vol 1",
		"Этажи":                  "этажи",
	}
	for in, want := range tcs {
		if got := fold(in); got != want {
			t.Errorf("fold(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFoldArtist(t *testing.T) {
	tcs := map[string]string{
		"The Hotknives":     "hotknives",
		"Os Novos Baianos":  "novos baianos",
		"Ramoncín":          "ramoncin",
		"Theweddingpresent": "theweddingpresent",
	}
	for in, want := range tcs {
		if got := foldArtist(in); got != want {
			t.Errorf("foldArtist(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTitleForms(t *testing.T) {
	tcs := []struct {
		title string
		want  []string
	}{
		{"Hunky Dory", []string{"Hunky Dory"}},
		{francisTrouble + " (Vol. 1)", []string{francisTrouble, francisTrouble + " (Vol. 1)"}},
		{deseo + " = Desire", []string{deseo, "Desire"}},
		{"Black Is Black / I Want A Name", []string{"Black Is Black / I Want A Name", "Black Is Black"}},
		{`New Values "Nuevos Valores"`, []string{"New Values", "Nuevos Valores", `New Values "Nuevos Valores"`}},
		{"..... Save The Tiger ", []string{"Save The Tiger"}},
		{" Conf\u200bó\u200bs i calent", []string{"Confós i calent"}},
	}
	for _, tc := range tcs {
		if got := titleForms(tc.title); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("titleForms(%q) = %q, want %q", tc.title, got, tc.want)
		}
	}
}

func TestSearchPlan(t *testing.T) {
	release := func(title string, artists ...entities.DiscogsArtist) *entities.DiscogsRelease {
		return &entities.DiscogsRelease{BasicInformation: entities.DiscogsBasicInformation{Title: title, Artists: artists}}
	}

	tcs := []struct {
		name    string
		release *entities.DiscogsRelease
		want    []entities.Album
	}{
		{
			name:    "filters, then free text",
			release: release(francisTrouble+" (Vol. 1)", entities.DiscogsArtist{Name: hammond}),
			want: []entities.Album{
				{Artist: hammond, Title: francisTrouble},
				{Artist: hammond, Title: francisTrouble, FreeText: true},
			},
		},
		{
			name:    "tries the other title of a translated release",
			release: release(deseo+" = Desire", entities.DiscogsArtist{Name: dylan}),
			want: []entities.Album{
				{Artist: dylan, Title: deseo},
				{Artist: dylan, Title: "Desire"},
				{Artist: dylan, Title: deseo, FreeText: true},
			},
		},
		{
			name:    "tries the artist as the release credits it",
			release: release(galeta, entities.DiscogsArtist{Name: jaumeSisa, ANV: "Sisa"}),
			want: []entities.Album{
				{Artist: jaumeSisa, Title: galeta},
				{Artist: "Sisa", Title: galeta},
				{Artist: jaumeSisa, Title: galeta, FreeText: true},
			},
		},
		{
			name:    "drops the Discogs disambiguation from the artist",
			release: release(blackIslands, entities.DiscogsArtist{Name: blackIslands + " (2)"}),
			want: []entities.Album{
				{Artist: blackIslands, Title: blackIslands},
				{Artist: blackIslands, Title: blackIslands, FreeText: true},
			},
		},
		{
			name:    "searches compilations by title only",
			release: release("Pulp Fiction", entities.DiscogsArtist{Name: "Various"}),
			want: []entities.Album{
				{Title: "Pulp Fiction"},
				{Title: "Pulp Fiction", FreeText: true},
			},
		},
		{
			name:    "skips unknown artists",
			release: release("UW0003", entities.DiscogsArtist{Name: "Unknown Artist"}),
			want:    nil,
		},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			names := namesOf(tc.release)
			if got := names.searchPlan(); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
