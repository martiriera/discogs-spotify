package server

import (
	"net/http"
	"text/template"

	"github.com/gin-gonic/gin"
	"github.com/pkg/errors"

	"github.com/martiriera/discogs-spotify/internal/adapters/spotify"
	errorWrapper "github.com/martiriera/discogs-spotify/internal/core/errors"
	"github.com/martiriera/discogs-spotify/internal/core/ports"
	"github.com/martiriera/discogs-spotify/internal/infrastructure/session"
	"github.com/martiriera/discogs-spotify/internal/usecases"
)

type APIRouter struct {
	playlistController *usecases.Controller
	userController     *usecases.GetSpotifyUser
	session            ports.SessionPort
	template           *template.Template
}

func NewAPIRouter(
	pc *usecases.Controller,
	getSpotifyUserUseCase *usecases.GetSpotifyUser,
	sessionPort ports.SessionPort,
	tmpl *template.Template) *APIRouter {
	router := &APIRouter{playlistController: pc, userController: getSpotifyUserUseCase, session: sessionPort, template: tmpl}
	return router
}

func (router *APIRouter) SetupRoutes(rg *gin.RouterGroup) {
	rg.GET("/", router.handleMain)
	rg.GET("/home", authTokenMiddleware(router.session), router.handleMain)
	rg.POST("/playlist",
		authTokenMiddleware(router.session),
		authUserMiddleware(*router.userController),
		router.handlePlaylistCreate,
	)
	rg.Static("/static", "./static")
}

func (router *APIRouter) handleMain(ctx *gin.Context) {
	if _, exists := GetContextValue(ctx, session.SpotifyTokenKey); exists {
		router.handleHome(ctx)
	} else {
		if err := router.template.ExecuteTemplate(ctx.Writer, "index.html", nil); err != nil {
			handleError(ctx, err)
		}
	}
}

func (router *APIRouter) handleHome(ctx *gin.Context) {
	if err := router.template.ExecuteTemplate(ctx.Writer, "home.html", nil); err != nil {
		handleError(ctx, err)
	}
}

func (router *APIRouter) handlePlaylistCreate(ctx *gin.Context) {
	username := ctx.PostForm("discogs_url")

	if username == "" {
		handleError(ctx, errorWrapper.ErrInvalidInput)
		return
	}

	pl, err := router.playlistController.CreatePlaylist(ctx, username)
	if err != nil {
		if errors.Is(err, spotify.ErrSpotifyUnauthorized) {
			redirectToLogin(ctx)
			return
		}
		handleError(ctx, err)
		return
	}

	responseBody := gin.H{
		"id":               pl.ID,
		"url":              pl.URL,
		"discogs_releases": pl.DiscogsReleases,
		"spotify_albums":   pl.SpotifyAlbums,
	}

	ctx.JSON(http.StatusOK, responseBody)
}
