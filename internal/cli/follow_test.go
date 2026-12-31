package cli

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFollowResumes(t *testing.T) {
	var pos atomic.Int32
	pos.Store(40)
	var streams atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token" || r.Method != "GET" {
			t.Error("unexpected request")
		}
		switch r.URL.Path {
		case "/api/v1/runs/r":
			status := "running"
			if pos.Load() == 44 {
				status = "succeeded"
			}
			_, _ = fmt.Fprintf(w, `{"runId":"r","eventPosition":%d,"status":"%s"}`, pos.Load(), status)
		case "/api/v1/runs/r/events":
			if r.Header.Get("Last-Event-ID") != fmt.Sprint(pos.Load()) {
				t.Errorf("cursor: %s", r.Header.Get("Last-Event-ID"))
			}
			w.Header().Set("Content-Type", "text/event-stream")
			send := func(n int32) {
				pos.Store(n)
				_, _ = fmt.Fprintf(w, "id: %d\ndata: {\"runId\":\"r\",\"eventId\":%d,\"type\":\"update\"}\n\n", n, n)
			}
			switch streams.Add(1) {
			case 1:
				send(41)
			case 2:
				send(41)
				send(42)
			case 3:
				pos.Store(43)
				w.WriteHeader(409)
			case 4:
				send(44)
			default:
				t.Error("extra connection")
				w.WriteHeader(400)
			}
		default:
			t.Error("unexpected path")
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var out bytes.Buffer
	s := session{Client: Client{Port: uint16(server.Listener.Addr().(*net.TCPAddr).Port), Token: "token"}, ctx: ctx, out: &out}
	if err := s.follow("r"); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"eventId":41`, `"eventId":42`, `"eventPosition":43`, `"eventId":44`, `"status":"succeeded"`} {
		if strings.Count(out.String(), field) != 1 {
			t.Fatalf("%s: %s", field, out.String())
		}
	}
}
