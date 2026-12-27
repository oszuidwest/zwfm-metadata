package outputs

import (
	"fmt"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"zwfm-metadata/config"
	"zwfm-metadata/core"
	"zwfm-metadata/utils"
)

// heartbeatMessage is sent as is, without payload mapping.
var heartbeatMessage = []byte(`{"type":"heartbeat"}`)

// WebSocketOutput broadcasts metadata to connected WebSocket clients in real-time.
type WebSocketOutput struct {
	*core.OutputBase
	core.PassiveComponent
	settings      config.WebSocketOutputConfig
	hub           *utils.WebSocketHub
	current       atomic.Value // replayed to newly connected clients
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

	output := &WebSocketOutput{
		OutputBase:    core.NewOutputBase(name),
		settings:      settings,
		hub:           utils.NewWebSocketHub(name),
		payloadMapper: mapper,
	}

	output.hub.SetHeartbeat(time.Duration(settings.HeartbeatInterval)*time.Second, heartbeatMessage)
	output.hub.SetOnConnect(output.current.Load)

	return output, nil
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

	payload := w.payloadMapper.Apply(msg)
	w.current.Store(payload)
	w.hub.Broadcast(payload)
	return nil
}
