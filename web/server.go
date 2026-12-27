// Package web serves the dashboard and metadata HTTP endpoints.
package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"zwfm-metadata/core"
	"zwfm-metadata/utils"
)

const (
	cacheControlNoCache = "public, max-age=0, must-revalidate"
	shutdownTimeout     = 15 * time.Second

	// dashboardHeartbeat must stay well below silenceTimeout in dashboard.js.
	dashboardHeartbeat = 10 * time.Second
)

type metadataUpdater interface {
	UpdateMetadata(update *core.MetadataRequest) error
}

// Server provides the HTTP dashboard, API endpoints, and WebSocket connections.
type Server struct {
	listener      net.Listener
	router        *core.MetadataRouter
	dashboardHub  *utils.WebSocketHub
	dashboardPage []byte
	assets        map[string]asset
}

type dashboardData struct {
	Inputs  []core.InputStatus  `json:"inputs"`
	Outputs []core.OutputStatus `json:"outputs"`
}

// NewServer opens the port, so that a second program on it stops before it sends anything.
func NewServer(port int, router *core.MetadataRouter, stationName, brandColor string) (*Server, error) {
	assets, err := iconAssets(brandColor)
	if err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return nil, err
	}

	s := &Server{
		listener:      listener,
		router:        router,
		dashboardHub:  utils.NewWebSocketHub("dashboard"),
		dashboardPage: []byte(dashboardHTML(stationName, brandColor, utils.Version, utils.GetBuildYear())),
		assets:        assets,
	}

	s.dashboardHub.SetOnConnect(s.getDashboardData)
	s.dashboardHub.SetHeartbeat(dashboardHeartbeat, []byte(`{"type":"heartbeat"}`))

	return s, nil
}

// Start serves HTTP until ctx is canceled or the server fails.
func (s *Server) Start(ctx context.Context) error {
	mux := http.NewServeMux()

	for path, a := range s.assets {
		mux.HandleFunc("GET "+path, serveAsset(a))
	}
	mux.HandleFunc("GET /{$}", serveAsset(asset{data: s.dashboardPage, contentType: "text/html; charset=utf-8"}))
	mux.HandleFunc("GET /input/dynamic", s.dynamicInputHandler)
	mux.HandleFunc("GET /ws/dashboard", s.dashboardHub.HandleConnection)

	for _, output := range s.router.GetOutputs() {
		if routeRegistrar, ok := output.(core.RouteRegistrar); ok {
			routeRegistrar.RegisterRoutes(mux)
		}
	}

	server := &http.Server{
		Handler:           noIndexMiddleware(mux),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	slog.Info("Starting web server", "address", s.listener.Addr())

	serverCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go s.startPeriodicDashboardUpdates(serverCtx)

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- server.Serve(s.listener)
	}()

	select {
	case err := <-serveErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		slog.Info("Shutting down web server")
		shutdownCtx, cancelShutdown := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancelShutdown()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return err
		}
		if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

func noIndexMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow, noarchive, nosnippet, noimageindex")
		next.ServeHTTP(w, req)
	})
}

func (s *Server) dynamicInputHandler(w http.ResponseWriter, req *http.Request) {
	query := req.URL.Query()
	inputName := query.Get("input")

	if inputName == "" {
		http.Error(w, "Missing required parameter: input", http.StatusBadRequest)
		return
	}

	input, exists := s.router.GetInput(inputName)
	if !exists {
		http.Error(w, fmt.Sprintf("Input '%s' not found", inputName), http.StatusNotFound)
		return
	}

	updater, ok := input.(metadataUpdater)
	if !ok {
		http.Error(w, fmt.Sprintf("Input '%s' is not a dynamic input", inputName), http.StatusBadRequest)
		return
	}

	err := updater.UpdateMetadata(&core.MetadataRequest{
		SongID:   query.Get("songID"),
		Artist:   query.Get("artist"),
		Title:    query.Get("title"),
		Duration: query.Get("duration"),
		Secret:   query.Get("secret"),
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "text/plain")
	if _, err := w.Write([]byte("OK")); err != nil {
		slog.Warn("Failed to write HTTP response", "error", err)
	}
}

// serveAsset lets browsers keep a copy but check it on every visit. ServeContent answers
// 304 while the copy is current.
func serveAsset(a asset) http.HandlerFunc {
	etag := fmt.Sprintf(`"%x"`, sha256.Sum256(a.data))
	return func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", a.contentType)
		w.Header().Set("Cache-Control", cacheControlNoCache)
		w.Header().Set("ETag", etag)

		http.ServeContent(w, req, "", time.Time{}, bytes.NewReader(a.data))
	}
}

func (s *Server) getDashboardData() any {
	return dashboardData{
		Inputs:  s.router.GetInputStatus(),
		Outputs: s.router.GetOutputStatus(),
	}
}

// startPeriodicDashboardUpdates broadcasts only changed dashboard state.
func (s *Server) startPeriodicDashboardUpdates(ctx context.Context) {
	ticks := time.NewTicker(time.Second)
	defer ticks.Stop()

	var lastSent []byte
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks.C:
			if s.dashboardHub.ClientCount() == 0 {
				continue
			}

			msg, err := json.Marshal(s.getDashboardData())
			if err != nil {
				slog.Error("Failed to marshal dashboard data", "error", err)
				continue
			}
			if bytes.Equal(msg, lastSent) {
				continue
			}
			lastSent = msg
			s.dashboardHub.BroadcastMessage(msg)
		}
	}
}
