package entities

// Album is an album to search for on Spotify.
type Album struct {
	// Artist is empty to search any artist, as for compilations.
	Artist string
	Title  string
	Year   int
	// FreeText searches artist and title as plain words instead of through
	// Spotify's album and artist filters, which miss names spelled differently.
	FreeText bool
}
