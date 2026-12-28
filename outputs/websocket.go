package outputs

import (
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"zwfm-metadata/config"
	"zwfm-metadata/core"
	"zwfm-metadata/utils"
)

// WebSocketOutput broadcasts metadata to connected WebSocket clients in real-time.
type WebSocketOutput struct {
	*core.OutputBase
	core.PassiveComponent
	settings      config.WebSocketOutputConfig
	hub           *utils.WebSocketHub
	payloadMapper *PayloadMapper
}

// NewWebSocketOutput creates a WebSocketOutput with the given name and settings.
func NewWebSocketOutput(name string, settings config.WebSocketOutputConfig) (*WebSocketOutput, error) {
	if settings.HeartbeatInterval < 0 {
		return nil, fmt.Errorf("heartbeatInterval must not be negative, got %d", settings.HeartbeatInterval)
	}

	mapper, err := NewPayloadMapper(settings.PayloadMapping)
	if err != nil {
		return nil, err
	}

	return &WebSocketOutput{
		OutputBase:    core.NewOutputBase(name),
		settings:      settings,
		hub:           utils.NewWebSocketHub(name, time.Duration(settings.HeartbeatInterval)*time.Second),
		payloadMapper: mapper,
	}, nil
}

// RegisterRoutes registers the WebSocket endpoint on the server mux.
func (w *WebSocketOutput) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+w.settings.Path, w.hub.HandleConnection)
	slog.Info("WebSocket route registered", "output", w.GetName(), "path", w.settings.Path)
}

// Send broadcasts metadata to all connected WebSocket clients.
func (w *WebSocketOutput) Send(st *core.StructuredText) error {
	msg := ConvertStructuredText(st)
	msg.Type = "metadata_update"

	w.hub.Broadcast(w.payloadMapper.Apply(msg))
	return nil
}
