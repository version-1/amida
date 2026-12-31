package cli

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLocalClient(t *testing.T) {
	token := NewToken()
	if token == "" || token == NewToken() {
		t.Fatal("missing fresh credential")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/workflows" || r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("unexpected request")
		}
		http.Redirect(w, r, "/other", http.StatusFound)
	}))
	defer server.Close()
	client := Client{Port: uint16(server.Listener.Addr().(*net.TCPAddr).Port), Token: token}
	res, err := client.Do(t.Context(), "GET", "/api/v1/workflows", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatal("followed redirect")
	}
	if _, err := client.Do(t.Context(), "GET", "https://example.com/", nil); err == nil {
		t.Fatal("accepted absolute URL")
	}
}
