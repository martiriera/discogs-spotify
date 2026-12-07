package server

import (
	"embed"
	"net/http"
	"text/template"

	"github.com/gin-gonic/gin"

	"github.com/martiriera/discogs-spotify/internal/core/ports"
	"github.com/martiriera/discogs-spotify/internal/usecases"
)

type Server struct {
	*gin.Engine
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.Engine.ServeHTTP(w, r)
}

//go:embed templates/*
var templateFS embed.FS

func NewServer(
	playlistController *usecases.Controller,
	authenticateSpotify *usecases.SpotifyAuthenticate,
	getSpotifyUser *usecases.GetSpotifyUser,
	session ports.SessionPort,
) *Server {
	s := &Server{Engine: gin.Default()}
	// Make gin.Context's Done/Err/Deadline/Value follow the request context, so a
	// client disconnect cancels the work the use cases do with the gin.Context.
	s.ContextWithFallback = true

	tmpl := template.Must(template.ParseFS(templateFS, "templates/*.html"))

	apiRouter := NewAPIRouter(playlistController, getSpotifyUser, session, tmpl)
	authRouter := NewAuthRouter(authenticateSpotify, session)

	authGroup := s.Group("/auth")
	authRouter.SetupRoutes(authGroup)

	apiGroup := s.Group("/")
	apiRouter.SetupRoutes(apiGroup)

	return s
}
