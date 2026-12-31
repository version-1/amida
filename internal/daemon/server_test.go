package daemon

import (
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestRoutes(t *testing.T) {
	h := handler(fstest.MapFS{"index.html": {Data: []byte("home")}})
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/", 200},
		{"GET", "/api/v1/health", 200},
		{"POST", "/api/v1/health", 405},
		{"GET", "/api/v1/workflows", 404},
		{"GET", "/assets/missing.js", 404},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != tc.status {
			t.Errorf("%s %s: got %d, want %d", tc.method, tc.path, rec.Code, tc.status)
		}
	}
}
