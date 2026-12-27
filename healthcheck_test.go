package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRunHealthcheck(t *testing.T) {
	for status, wantErr := range map[int]bool{
		http.StatusOK:                 false,
		http.StatusNoContent:          false,
		http.StatusSwitchingProtocols: true,
		http.StatusMultipleChoices:    true,
		http.StatusServiceUnavailable: true,
	} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
			}))
			t.Cleanup(server.Close)

			err := runHealthcheck(t.Context(), server.URL)
			if (err != nil) != wantErr {
				t.Fatalf("runHealthcheck() error = %v, wantErr %v", err, wantErr)
			}
		})
	}
}

func TestRunHealthcheckUnreachableServer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	server.Close()

	if err := runHealthcheck(t.Context(), server.URL); err == nil {
		t.Fatal("runHealthcheck() error = nil, want error for unreachable server")
	}
}
