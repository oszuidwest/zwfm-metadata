package outputs

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"zwfm-metadata/config"
	"zwfm-metadata/core"
)

func TestURLOutput_SendsBearerTokenAndPayload(t *testing.T) {
	for wantTitle, mapping := range map[string]map[string]any{"Test": nil, "TEST": {"title": "{{.title | upper}}"}} {
		var authorization string
		var body map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authorization = r.Header.Get("Authorization")
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode body: %v", err)
			}
			w.WriteHeader(http.StatusNoContent)
		}))
		t.Cleanup(server.Close)

		output, err := NewURLOutput("test", config.URLOutputConfig{
			URL:            server.URL,
			Method:         http.MethodPost,
			BearerToken:    "secret",
			PayloadMapping: mapping,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := output.Send(&core.StructuredText{Title: "Test"}); err != nil {
			t.Fatal(err)
		}

		if authorization != "Bearer secret" || body["title"] != wantTitle {
			t.Errorf("authorization = %q, title = %v, want Bearer secret and %s", authorization, body["title"], wantTitle)
		}
	}
}

func TestURLOutputReportsRedirect(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle("/old", http.RedirectHandler("/new?key=secret", http.StatusMovedPermanently))
	mux.HandleFunc("/new", func(http.ResponseWriter, *http.Request) {
		t.Error("redirect was followed")
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	for _, method := range []string{http.MethodGet, http.MethodPost} {
		output, err := NewURLOutput("test", config.URLOutputConfig{URL: server.URL + "/old", Method: method})
		if err != nil {
			t.Fatal(err)
		}
		err = output.Send(&core.StructuredText{Title: "Test"})
		if want := "send " + method + " request: status 301"; err == nil || err.Error() != want {
			t.Errorf("Send() error = %v, want %s", err, want)
		}
	}
}

func TestURLOutputEscapesTemplateValuesByURLComponent(t *testing.T) {
	checkRequestURI(t, http.MethodGet, "/metadata/{{.title}}?title={{.title}}", "Foo Bar/Baz+Q",
		"/metadata/Foo%20Bar%2FBaz+Q?title=Foo+Bar%2FBaz%2BQ")
}

func TestURLOutputEscapesAfterTemplateFunctions(t *testing.T) {
	tests := []struct {
		template string
		want     string
	}{
		{template: `{{.title | upper}}`, want: "+CAF%C3%89INE+"},
		{template: `{{.title | trim}}`, want: "Caf%C3%A9ine"},
		{template: `{{printf "%.5s" .title}}`, want: "+Caf%C3%A9"},
		{template: `{{len .title}}`, want: "10"},
		{template: `{{$t := .title}}{{$t}}`, want: "+Caf%C3%A9ine+"},
		{template: `{{if .title}}{{.title}}{{end}}`, want: "+Caf%C3%A9ine+"},
		{template: `{{if .artist}}x{{else}}{{.title}}{{end}}`, want: "+Caf%C3%A9ine+"},
		{template: `{{with .title}}{{.}}{{end}}`, want: "+Caf%C3%A9ine+"},
		{template: `{{with .artist}}x{{else}}{{.title}}{{end}}`, want: "+Caf%C3%A9ine+"},
		{template: `{{range 1}}{{$.title}}{{end}}`, want: "+Caf%C3%A9ine+"},
		{template: `{{range 0}}x{{else}}{{.title}}{{end}}`, want: "+Caf%C3%A9ine+"},
		{template: `{{define "t"}}{{.title}}{{end}}{{template "t" .}}`, want: "+Caf%C3%A9ine+"},
	}
	for _, tt := range tests {
		t.Run(tt.template, func(t *testing.T) {
			checkRequestURI(t, http.MethodGet, "?t="+tt.template, " Caféine ", "/?t="+tt.want)
		})
	}
}

func TestURLOutputEncodesLiteralQuerySpaces(t *testing.T) {
	tests := []struct {
		name   string
		method string
		query  string
		want   string
	}{
		{name: "template", method: http.MethodGet, query: "t={{.title}} - x", want: "t=Song%20-%20x"},
		{name: "static", method: http.MethodGet, query: "t=a b", want: "t=a%20b"},
		{name: "post", method: http.MethodPost, query: "t=a b", want: "t=a%20b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkRequestURI(t, tt.method, "?"+tt.query, "Song", "/?"+tt.want)
		})
	}
}

func checkRequestURI(t *testing.T, method, target, title, want string) {
	t.Helper()
	var got string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.RequestURI
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	output, err := NewURLOutput("test", config.URLOutputConfig{URL: server.URL + target, Method: method})
	if err != nil {
		t.Fatal(err)
	}
	if err := output.Send(&core.StructuredText{Title: title}); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("request URI = %q, want %q", got, want)
	}
}
