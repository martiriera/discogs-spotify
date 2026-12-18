package client

import (
	"net/http"
	"time"

	"github.com/hashicorp/go-retryablehttp"
)

type HTTPClientFactory struct{}

func NewHTTPClientFactory() *HTTPClientFactory {
	return &HTTPClientFactory{}
}

func (*HTTPClientFactory) CreateClient(timeout time.Duration, retryAttempts int, retryDelay time.Duration) HTTPClient {
	retryClient := retryablehttp.NewClient()
	retryClient.RetryMax = retryAttempts
	retryClient.RetryWaitMin = retryDelay
	retryClient.RetryWaitMax = retryDelay * 10

	retryClient.HTTPClient.Timeout = timeout

	retryClient.Logger = nil // Disable default logger

	return retryClient.StandardClient()
}

// CreateDiscogsClient returns a client for the Discogs API. Discogs requires
// authentication on every endpoint, so token (a personal access token) is
// sent on each request when set.
func (f *HTTPClientFactory) CreateDiscogsClient(
	timeout time.Duration, retryAttempts int, retryDelay time.Duration, token string,
) HTTPClient {
	client := f.CreateClient(timeout, retryAttempts, retryDelay)

	transport := client.(*http.Client).Transport
	if transport == nil {
		transport = http.DefaultTransport
	}

	client.(*http.Client).Transport = &discogsTransport{
		base:      transport,
		userAgent: "DiscogsSpotify/1.0",
		token:     token,
	}

	return client
}

func (f *HTTPClientFactory) CreateSpotifyClient(timeout time.Duration, retryAttempts int, retryDelay time.Duration) HTTPClient {
	client := f.CreateClient(timeout, retryAttempts, retryDelay)

	return client
}

// discogsTransport adds the User-Agent and, when a token is set, the
// Authorization header that the Discogs API expects.
type discogsTransport struct {
	base      http.RoundTripper
	userAgent string
	token     string
}

// RoundTrip implements the http.RoundTripper interface
func (t *discogsTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("User-Agent", t.userAgent)
	if t.token != "" {
		req.Header.Set("Authorization", "Discogs token="+t.token)
	}
	return t.base.RoundTrip(req)
}
