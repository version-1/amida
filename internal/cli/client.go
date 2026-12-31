package cli

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// NewToken issues a process-local credential. Never include it in the daemon URL.
func NewToken() string {
	return rand.Text()
}

// Client sends credentials only to the selected loopback listener.
type Client struct {
	Port  uint16
	Token string
}

func (c Client) Do(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	return c.send(ctx, method, path, body, "")
}

func (c Client) send(ctx context.Context, method, path string, body io.Reader, cursor string) (*http.Response, error) {
	u, err := url.ParseRequestURI(path)
	if err != nil || u.IsAbs() || u.Host != "" || c.Port == 0 || c.Token == "" {
		return nil, errors.New("invalid local API request")
	}
	u.Scheme = "http"
	u.Host = fmt.Sprintf("127.0.0.1:%d", c.Port)
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if cursor != "" {
		req.Header.Set("Last-Event-ID", cursor)
		req.Header.Set("Accept", "text/event-stream")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return http.DefaultTransport.RoundTrip(req)
}
