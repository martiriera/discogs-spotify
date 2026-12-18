package entities

import "strings"

type DiscogsResponse interface {
	GetPagination() DiscogsPagination
	GetReleases() []DiscogsRelease
}

type DiscogsCollectionResponse struct {
	Pagination DiscogsPagination `json:"pagination"`
	Releases   []DiscogsRelease  `json:"releases"`
}

func (r *DiscogsCollectionResponse) GetPagination() DiscogsPagination {
	return r.Pagination
}

func (r *DiscogsCollectionResponse) GetReleases() []DiscogsRelease {
	return r.Releases
}

type DiscogsWantlistResponse struct {
	Pagination DiscogsPagination `json:"pagination"`
	Wants      []DiscogsRelease  `json:"wants"`
}

func (r *DiscogsWantlistResponse) GetPagination() DiscogsPagination {
	return r.Pagination
}

func (r *DiscogsWantlistResponse) GetReleases() []DiscogsRelease {
	return r.Wants
}

type DiscogsListResponse struct {
	CreatedTs   string            `json:"created_ts"`
	ModifiedTs  string            `json:"modified_ts"`
	Name        string            `json:"name"`
	ListID      int               `json:"list_id"`
	URL         string            `json:"url"`
	Items       []DiscogsListItem `json:"items"`
	ResourceURL string            `json:"resource_url"`
	Public      bool              `json:"public"`
	Description string            `json:"description"`
}

func (*DiscogsListResponse) GetPagination() DiscogsPagination {
	return DiscogsPagination{}
}

// GetReleases returns the list's releases and masters. Artists and labels in
// the list are left out: they are not albums.
func (r *DiscogsListResponse) GetReleases() []DiscogsRelease {
	releases := make([]DiscogsRelease, 0, len(r.Items))
	for _, item := range r.Items {
		if item.Type != "" && item.Type != listItemRelease && item.Type != listItemMaster {
			continue
		}
		// display_title is "Artist - Title". An artist name may hold " - " too,
		// which this can't tell apart.
		artist, title, ok := strings.Cut(item.DisplayTitle, " - ")
		if !ok {
			continue
		}
		releases = append(releases, DiscogsRelease{
			BasicInformation: DiscogsBasicInformation{
				ID:      item.ID,
				Title:   title,
				Artists: []DiscogsArtist{{Name: artist}},
			},
		})
	}
	return releases
}

// Types of DiscogsListItem.
const (
	listItemRelease = "release"
	listItemMaster  = "master"
)

type DiscogsPagination struct {
	Page    int `json:"page"`
	Pages   int `json:"pages"`
	PerPage int `json:"per_page"`
	Items   int `json:"items"`
	Urls    struct {
		Last string `json:"last"`
		Next string `json:"next"`
	} `json:"urls"`
}

type DiscogsRelease struct {
	ID               int                     `json:"id"`
	InstanceID       int                     `json:"instance_id"`
	DateAdded        string                  `json:"date_added"`
	BasicInformation DiscogsBasicInformation `json:"basic_information"`
}

type DiscogsBasicInformation struct {
	ID       int             `json:"id"`
	MasterID int             `json:"master_id"`
	Title    string          `json:"title"`
	Year     int             `json:"year"`
	Artists  []DiscogsArtist `json:"artists"`
	Formats  []DiscogsFormat `json:"formats"`
}

type DiscogsArtist struct {
	Name string `json:"name"`
	// ANV is the artist name variation printed on this release, such as
	// "Sisa" for Jaume Sisa. Empty when the release uses Name.
	ANV string `json:"anv"`
}

type DiscogsFormat struct {
	Name         string   `json:"name"`
	Quantity     string   `json:"qty"`
	Descriptions []string `json:"descriptions"`
}

type DiscogsListItem struct {
	Comment      string `json:"comment"`
	DisplayTitle string `json:"display_title"`
	URI          string `json:"uri"`
	ImageURL     string `json:"image_url"`
	ResourceURL  string `json:"resource_url"`
	Type         string `json:"type"`
	ID           int    `json:"id"`
}
