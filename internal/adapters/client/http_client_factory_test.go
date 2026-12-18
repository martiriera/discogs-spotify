package client

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDiscogsClientHeaders(t *testing.T) {
	tests := []struct {
		name     string
		token    string
		wantAuth string
	}{
		{name: "sends token when set", token: "abc123", wantAuth: "Discogs token=abc123"},
		{name: "omits authorization without token", token: "", wantAuth: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotAuth, gotUA string
			srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				gotAuth = r.Header.Get("Authorization")
				gotUA = r.Header.Get("User-Agent")
			}))
			defer srv.Close()

			c := NewHTTPClientFactory().CreateDiscogsClient(time.Second, 0, time.Millisecond, tt.token)
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, http.NoBody)
			resp, err := c.Do(req)
			if err != nil {
				t.Fatalf("request failed: %v", err)
			}
			resp.Body.Close()

			if gotAuth != tt.wantAuth {
				t.Errorf("Authorization = %q, want %q", gotAuth, tt.wantAuth)
			}
			if gotUA != "DiscogsSpotify/1.0" {
				t.Errorf("User-Agent = %q, want %q", gotUA, "DiscogsSpotify/1.0")
			}
		})
	}
}
