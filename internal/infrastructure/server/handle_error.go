package server

import (
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/martiriera/discogs-spotify/internal/adapters/discogs"
	errorWrapper "github.com/martiriera/discogs-spotify/internal/core/errors"
	"github.com/martiriera/discogs-spotify/internal/usecases"
)

// Messages shown to the user. home.html capitalizes the first letter and adds
// a full stop, so keep them lower-case without trailing punctuation.
const (
	msgMissingDiscogsURL = "please enter a Discogs collection, wantlist or list URL"
	msgInvalidDiscogsURL = "this is not a Discogs collection, wantlist or list URL"
	msgDiscogsPrivate    = "this Discogs collection, wantlist or list is private"
	msgDiscogsNotFound   = "this Discogs user or list does not exist"
	msgNoReleases        = "no releases found at this Discogs URL"
	msgLoginFailed       = "Spotify login failed, please try again"
	msgInternal          = "internal server error"
)

const loginPath = "/auth/login"

// errorResponse maps an error to the HTTP status and the message shown to the
// user. Only these fixed messages reach the client; anything unrecognized is a
// 500 with a generic message.
func errorResponse(err error) (status int, message string) {
	switch {
	case errors.Is(err, errorWrapper.ErrInvalidInput):
		return http.StatusBadRequest, msgMissingDiscogsURL
	case errors.Is(err, usecases.ErrInvalidDiscogsURL):
		return http.StatusBadRequest, msgInvalidDiscogsURL
	case errors.Is(err, discogs.ErrUnauthorized):
		return http.StatusUnauthorized, msgDiscogsPrivate
	case errors.Is(err, discogs.ErrNotFound):
		return http.StatusNotFound, msgDiscogsNotFound
	case errors.Is(err, usecases.ErrNoReleases):
		return http.StatusUnprocessableEntity, msgNoReleases
	case errors.Is(err, usecases.ErrNoCode),
		errors.Is(err, usecases.ErrRedirectStateParamMismatch):
		return http.StatusBadRequest, msgLoginFailed
	default:
		return http.StatusInternalServerError, msgInternal
	}
}

// handleError logs the full error and responds with its safe status and message.
func handleError(ctx *gin.Context, err error) {
	status, message := errorResponse(err)
	log.Printf("%s %s: %d: %v", ctx.Request.Method, ctx.Request.URL.Path, status, err)
	ctx.AbortWithStatusJSON(status, gin.H{"error": message})
}

// redirectToLogin sends the user to the Spotify login. htmx requests are XHRs,
// which follow a 3xx silently instead of navigating, so they get an
// HX-Redirect header that htmx turns into a page navigation.
func redirectToLogin(ctx *gin.Context) {
	if ctx.GetHeader("HX-Request") == "true" {
		ctx.Header("HX-Redirect", loginPath)
		ctx.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	ctx.Redirect(http.StatusFound, loginPath)
	ctx.Abort()
}
