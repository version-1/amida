package daemon

import (
	"encoding/json"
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
		{"GET", "/api/v1/workflows", 501},
		{"POST", "/api/v1/workflows/w1/runs", 501},
		{"GET", "/api/v1/runs/r1", 501},
		{"POST", "/api/v1/runs/r1/cancel", 501},
		{"GET", "/api/v1/runs/r1/events", 501},
		{"GET", "/assets/missing.js", 404},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != tc.status {
			t.Errorf("%s %s: got %d, want %d", tc.method, tc.path, rec.Code, tc.status)
		}
		if tc.status == 501 {
			var body struct{ Code, Message string }
			if rec.Header().Get("Content-Type") != "application/json" ||
				json.Unmarshal(rec.Body.Bytes(), &body) != nil || body.Code != "not_implemented" || body.Message == "" {
				t.Errorf("%s: unexpected error response %s", tc.path, rec.Body)
			}
		}
	}
}
