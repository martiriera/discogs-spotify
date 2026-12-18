package usecases

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"

	"github.com/gin-gonic/gin"

	"github.com/pkg/errors"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/spotify"

	"github.com/martiriera/discogs-spotify/internal/core/ports"
	"github.com/martiriera/discogs-spotify/internal/infrastructure/session"
)

var oauthState, _ = generateRandomState()

// Callback errors caused by the request itself rather than by the server.
var (
	ErrNoCode                     = errors.New("spotify: no code in callback")
	ErrRedirectStateParamMismatch = errors.New("spotify: redirect state parameter doesn't match")
	// ErrErrorInCallback wraps the `error` query parameter Spotify sends, e.g. access_denied.
	ErrErrorInCallback = errors.New("spotify: error in callback")
)

const (
	ErrExchangingCode = "spotify: error exchanging code"
	ErrSavingSession  = "spotify: error saving session"

	randomStateLength = 16
)

var scopes = []string{
	"user-read-private",
	"user-read-email",
	"playlist-modify-public",
	"playlist-modify-private",
}

// OAuth2Config is an interface that wraps the oauth2.Config methods we need
type OAuth2Config interface {
	AuthCodeURL(state string, opts ...oauth2.AuthCodeOption) string
	Exchange(ctx context.Context, code string, opts ...oauth2.AuthCodeOption) (*oauth2.Token, error)
}

type SpotifyAuthenticate struct {
	config     OAuth2Config
	oauthState string
}

func NewSpotifyAuthenticate(clientID, clientSecret, redirectURL string) *SpotifyAuthenticate {
	return &SpotifyAuthenticate{
		config: &oauth2.Config{
			ClientID:     clientID,
			ClientSecret: clientSecret,
			RedirectURL:  redirectURL,
			Scopes:       scopes,
			Endpoint:     spotify.Endpoint,
		},
		oauthState: oauthState,
	}
}

// NewSpotifyAuthenticateWithConfig creates a new SpotifyAuthenticate with a custom OAuth2 config
// This is mainly used for testing purposes
func NewSpotifyAuthenticateWithConfig(config OAuth2Config, oauthState string) *SpotifyAuthenticate {
	return &SpotifyAuthenticate{
		config:     config,
		oauthState: oauthState,
	}
}

func (o *SpotifyAuthenticate) GetAuthURL() string {
	return o.config.AuthCodeURL(o.oauthState, oauth2.AccessTypeOffline)
}

func (o *SpotifyAuthenticate) GenerateToken(ctx context.Context, code string) (*oauth2.Token, error) {
	if code == "" {
		return nil, ErrNoCode
	}

	token, err := o.config.Exchange(ctx, code)
	if err != nil {
		return nil, errors.Wrap(err, ErrExchangingCode)
	}
	return token, nil
}

func (o *SpotifyAuthenticate) GenerateTokenFromGin(ctx *gin.Context) (*oauth2.Token, error) {
	values := ctx.Request.URL.Query()
	if err := values.Get("error"); err != "" {
		return nil, fmt.Errorf("%w: %s", ErrErrorInCallback, err)
	}
	code := values.Get("code")
	if code == "" {
		return nil, ErrNoCode
	}
	actualState := values.Get("state")
	if actualState != o.oauthState {
		return nil, ErrRedirectStateParamMismatch
	}

	return o.GenerateToken(ctx, code)
}

func (*SpotifyAuthenticate) StoreToken(ctx *gin.Context, s ports.SessionPort, token *oauth2.Token) error {
	err := s.SetData(ctx.Request, ctx.Writer, session.SpotifyTokenKey, token)

	if err != nil {
		return errors.Wrap(err, ErrSavingSession)
	}

	return nil
}

func generateRandomState() (string, error) {
	b := make([]byte, randomStateLength)
	_, err := rand.Read(b)
	if err != nil {
		return "", err
	}
	return base64.URLEncoding.EncodeToString(b), nil
}
