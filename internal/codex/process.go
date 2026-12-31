package codex

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os/exec"
	"sync"
	"time"

	"github.com/version-1/amida/internal/codex/protocol/generated"
)

type stdio struct {
	io.ReadCloser
	io.WriteCloser
}

func (s stdio) Close() error {
	return errors.Join(s.WriteCloser.Close(), s.ReadCloser.Close())
}

// A secret can span arbitrary writes. Never forward any part of stderr.
type maskedStderr struct {
	once sync.Once
}

func (m *maskedStderr) Write(p []byte) (int, error) {
	m.once.Do(func() { slog.Warn("codex app-server stderr", "output", "[REDACTED]") })
	return len(p), nil
}

func launch(cmd *exec.Cmd) (stdio, error) {
	in, err := cmd.StdinPipe()
	if err != nil {
		return stdio{}, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		_ = in.Close()
		return stdio{}, err
	}
	cmd.Stderr = &maskedStderr{}
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return stdio{}, err
	}
	return stdio{out, in}, nil
}

// Wait only after closing the transport, so Wait cannot close stdout while
// the reader is consuming a response. Bound the grace period for a stuck child.
func reap(cmd *exec.Cmd) {
	timer := time.AfterFunc(time.Second, func() { _ = cmd.Process.Kill() })
	defer timer.Stop()
	_ = cmd.Wait()
}

func connectProcess(ctx context.Context, pipes stdio, generation uint64, b *Approvals) (*Transport, Status, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var handlers map[string]Handler
	if b != nil {
		handlers = b.handlers()
	}
	t, err := Open(ctx, pipes, generation, generated.ClientInfo{Name: "amida", Version: "1"}, handlers, nil)
	if err != nil {
		return nil, Status{}, err
	}
	status, err := probe(ctx, t)
	if err != nil {
		t.Close()
		return nil, Status{}, err
	}
	return t, status, nil
}
