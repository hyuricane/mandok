package web

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/labstack/echo/v4"
)

func TestStaticCacheHeaders(t *testing.T) {
	app := echo.New()
	mockFS := fstest.MapFS{
		"bundle.CmpWXEAw.js":  &fstest.MapFile{Data: []byte("console.log('bundle')")},
		"codicon.DCmgc-ay.ttf": &fstest.MapFile{Data: []byte("font")},
		"alpine-data.js":      &fstest.MapFile{Data: []byte("console.log('data')")},
		"editor.worker.js":    &fstest.MapFile{Data: []byte("console.log('worker')")},
	}
	mountStatics(app, map[string][]fs.FS{
		"/static": {mockFS},
	})

	tests := []struct {
		path            string
		wantImmutableCC bool
	}{
		{"/static/bundle.CmpWXEAw.js", true},
		{"/static/codicon.DCmgc-ay.ttf", true},
		{"/static/alpine-data.js", false},
		{"/static/editor.worker.js", false},
	}

	for _, tt := range tests {
		req := httptest.NewRequest(http.MethodGet, tt.path, nil)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d", tt.path, rec.Code)
		}
		cc := rec.Header().Get("Cache-Control")
		if tt.wantImmutableCC && cc != "public, max-age=31536000, immutable" {
			t.Errorf("%s: expected immutable Cache-Control, got %q", tt.path, cc)
		}
		if !tt.wantImmutableCC && cc != "" {
			t.Errorf("%s: expected no immutable Cache-Control, got %q", tt.path, cc)
		}
	}
}
