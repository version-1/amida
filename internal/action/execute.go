package action

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os/exec"
	"time"
)

// Large payloads should be passed as artifact references.
const maxOutput = 8 << 20

type stdout struct {
	buf      bytes.Buffer
	stop     context.CancelFunc
	overflow bool
}

func (w *stdout) Write(p []byte) (int, error) {
	if len(p) > maxOutput-w.buf.Len() {
		w.overflow = true
		w.stop()
		return 0, io.ErrShortWrite
	}
	return w.buf.Write(p)
}

func command(ctx context.Context, d Definition, workspace string, input []byte) ([]byte, Failure) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	cmd := exec.CommandContext(ctx, d.Command, d.Args...)
	cmd.Dir = workspace
	cmd.Stdin = bytes.NewReader(input)
	// Bound the wait for inherited pipes if a descendant outlives the command.
	cmd.WaitDelay = time.Second
	out := stdout{stop: stop}
	cmd.Stdout = &out
	err := cmd.Run()
	switch {
	case out.overflow:
		return nil, Validation
	case errors.Is(err, fs.ErrPermission):
		return nil, Permission
	case err != nil:
		return nil, Execution
	}
	return out.buf.Bytes(), ""
}

func networkFailure(err error) Failure {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return Timeout
	}
	return Transient
}

func (e Executor) request(ctx context.Context, d Definition, input []byte, hasInput bool) ([]byte, Failure) {
	var body io.Reader
	if hasInput {
		body = bytes.NewReader(input)
	}
	req, err := http.NewRequestWithContext(ctx, d.Method, d.URL, body)
	if err != nil {
		return nil, Validation
	}
	if hasInput {
		req.Header.Set("Content-Type", "application/json")
	}
	// Never replay a secret-bearing request at a redirect destination.
	client := http.Client{Transport: e.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, networkFailure(err)
	}
	defer func() { _ = res.Body.Close() }()
	switch res.StatusCode {
	case http.StatusTooManyRequests:
		return nil, RateLimit
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, Permission
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return nil, Timeout
	}
	if res.StatusCode >= 500 {
		return nil, Transient
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, Execution
	}
	if d.Method == "HEAD" || res.StatusCode == http.StatusNoContent || res.StatusCode == http.StatusResetContent {
		return []byte("null"), ""
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxOutput+1))
	if err != nil {
		return nil, networkFailure(err)
	}
	if len(data) > maxOutput {
		return nil, Validation
	}
	return data, ""
}
