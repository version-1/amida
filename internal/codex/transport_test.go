package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/version-1/amida/internal/codex/protocol/generated"
)

func TestRegeneration(t *testing.T) {
	if _, err := exec.LookPath("codex"); err != nil {
		t.Skip("codex CLI unavailable")
	}
	if out, err := exec.Command("node", "protocol/generate.mjs", "--check").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

type countedStream struct {
	net.Conn
	closes atomic.Int32
}

func (s *countedStream) Close() error {
	s.closes.Add(1)
	return s.Conn.Close()
}

type peer struct {
	*testing.T
	net.Conn
	*bufio.Reader
	ctx  context.Context
	logs bytes.Buffer
}

func (p *peer) read() message {
	p.Helper()
	line, err := p.ReadBytes('\n')
	if err != nil {
		p.Fatal(err)
	}
	var m message
	if err = json.Unmarshal(line, &m); err != nil {
		p.Fatal(err)
	}
	return m
}

func (p *peer) send(line string, args ...any) {
	p.Helper()
	if _, err := fmt.Fprintf(p.Conn, line+"\n", args...); err != nil {
		p.Fatal(err)
	}
}

const approval = "item/commandExecution/requestApproval"

func connect(t *testing.T, generation uint64, h Handler) (*Transport, *peer) {
	t.Helper()
	client, server := net.Pipe()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	t.Cleanup(func() { _ = client.Close(); _ = server.Close() })
	deadline, _ := ctx.Deadline()
	if err := server.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	p := &peer{T: t, Conn: server, Reader: bufio.NewReader(server), ctx: ctx}
	opened := make(chan *Transport, 1)
	go func() {
		tr, err := Open(ctx, &countedStream{Conn: client}, generation, generated.ClientInfo{Name: "amida", Version: "1"}, map[string]Handler{approval: h}, slog.New(slog.NewTextHandler(&p.logs, nil)))
		if err != nil {
			t.Error(err)
		}
		opened <- tr
	}()
	init := p.read()
	var params generated.InitializeParams
	if init.Method != "initialize" || string(init.ID) != "1" || json.Unmarshal(init.Params, &params) != nil || params.ClientInfo.Name != "amida" || params.ClientInfo.Version != "1" {
		t.Fatal(init)
	}
	p.send(`{"id":1,"result":{"userAgent":"fake","platformFamily":"unix","platformOs":"linux","codexHome":"/tmp","future":123},"extra":true}`)
	if ack := p.read(); ack.Method != "initialized" || ack.ID != nil {
		t.Fatal(ack)
	}
	tr := <-opened
	if tr == nil {
		t.Fatal("open failed")
	}
	t.Cleanup(tr.Close)
	return tr, p
}

func (p *peer) call(tr *Transport, method string) <-chan error {
	done := make(chan error, 1)
	go func() {
		var result struct{ Value string }
		err := tr.Call(p.ctx, method, struct{}{}, &result)
		if err == nil && result.Value != method {
			err = fmt.Errorf("got %q for %q", result.Value, method)
		}
		done <- err
	}()
	return done
}

func TestBidirectional(t *testing.T) {
	started := make(chan Request, 1)
	release := make(chan struct{})
	tr, p := connect(t, 42, func(ctx context.Context, r Request) (any, *RPCError) {
		started <- r
		select {
		case <-release:
		case <-ctx.Done():
		}
		return map[string]string{"decision": "accept"}, nil
	})
	a := p.call(tr, "a")
	first := p.read()
	b := p.call(tr, "b")
	second := p.read()
	p.send(`{"method":%q,"id":%s,"params":{"future":1}}`, approval, first.ID)
	select {
	case r := <-started:
		if r.RequestKey != (RequestKey{42, string(first.ID)}) {
			t.Fatal(r)
		}
	case <-p.ctx.Done():
		t.Fatal("approval never started")
	}
	p.send(`{"id":%s,"result":{"Value":"b","extra":true}}`, second.ID)
	p.send(`{"id":%s,"result":{"Value":"a"}}`, first.ID)
	if err := <-b; err != nil {
		t.Fatal(err)
	}
	if err := <-a; err != nil {
		t.Fatal(err)
	}
	close(release)
	if m := p.read(); string(m.ID) != string(first.ID) || string(m.Result) != `{"decision":"accept"}` {
		t.Fatal(m)
	}
}

func TestUnknownMethods(t *testing.T) {
	tr, p := connect(t, 1, nil)
	p.send(`{"method":"future/event","params":{"secret":"PRIVATE"}}`)
	p.send(`{"method":"future/request","id":"7","params":{"extra":true}}`)
	m := p.read()
	if string(m.ID) != `"7"` || m.Error == nil || m.Error.Code != -32601 {
		t.Fatal(m)
	}
	if s := p.logs.String(); !strings.Contains(s, "future/event") || strings.Contains(s, "PRIVATE") || strings.Contains(s, "secret") {
		t.Fatal(s)
	}
	p.send(`{"method":"account/updated","params":{"future":true,"threadId":"ignored"}}`)
	if e, err := tr.Next(p.ctx); err != nil || e.Method != "account/updated" || e.AttemptID != "" {
		t.Fatal(e, err)
	}
}

func TestNotificationScopes(t *testing.T) {
	tr, p := connect(t, 3, nil)
	p.send(`{"method":"turn/started","params":{"threadId":"a","turn":{"id":"1"}}}`)
	p.send(`{"method":"thread/started","params":{"thread":{"id":"a"}}}`)
	p.send(`{"method":"item/agentMessage/delta","params":{"threadId":"b","turnId":"1"}}`)
	p.send(`{"method":"turn/completed","params":{"threadId":"a","turn":{"id":"1","extra":true}}}`)
	p.send(`{"method":"skills/changed","params":{}}`)
	check := func(method, id string) {
		t.Helper()
		e, err := tr.Next(p.ctx)
		if err != nil || e.Generation != 3 || e.Method != method || e.AttemptID != id {
			t.Fatal(e, err)
		}
	}
	check("skills/changed", "")
	for _, tc := range []struct {
		scope           Scope
		attempt, method string
	}{
		{Scope{"b", "1"}, "other", "item/agentMessage/delta"},
		{Scope{"a", ""}, "thread", "thread/started"},
		{Scope{"a", "1"}, "first", "turn/started"},
	} {
		if err := tr.Bind(tc.scope, tc.attempt); err != nil {
			t.Fatal(err)
		}
		check(tc.method, tc.attempt)
	}
	check("turn/completed", "first")
	if tr.Bind(Scope{"a", "1"}, "conflict") == nil {
		t.Fatal("reassigned turn")
	}
	p.send(`{"method":"turn/diff/updated","params":{"threadId":"a","turnId":"1"}}`)
	check("turn/diff/updated", "first")
}

func TestDisconnect(t *testing.T) {
	canceled := make(chan struct{})
	old, p := connect(t, 10, func(ctx context.Context, r Request) (any, *RPCError) {
		<-ctx.Done()
		close(canceled)
		return nil, nil
	})
	done := p.call(old, "interrupted")
	id := p.read().ID
	p.send(`{"id":%s,"method":%q,"params":{}}`, id, approval)
	_ = p.Close()
	if err := <-done; !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	select {
	case <-canceled:
	case <-p.ctx.Done():
		t.Fatal("handler still running")
	}
	next, q := connect(t, 11, nil)
	retry := q.call(next, "fresh")
	if m := q.read(); string(m.ID) != string(id) {
		t.Fatal(m)
	}
	q.send(`{"id":%s,"result":{"Value":"fresh"}}`, id)
	if err := <-retry; err != nil {
		t.Fatal(err)
	}
	if err := old.Call(q.ctx, "stale", nil, nil); !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
}

func TestRejectedInitialize(t *testing.T) {
	client, server := net.Pipe()
	defer func() { _ = server.Close() }()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	go func() {
		_, _ = bufio.NewReader(server).ReadBytes('\n')
		_, _ = fmt.Fprintln(server, `{"id":1,"error":{"code":-1,"message":"rejected"}}`)
	}()
	_, err := Open(ctx, client, 1, generated.ClientInfo{}, nil, nil)
	var rpc *RPCError
	if !errors.As(err, &rpc) || rpc.Code != -1 {
		t.Fatal(err)
	}
	if n, err := server.Read(make([]byte, 1)); n != 0 || err != io.EOF {
		t.Fatal("unexpected initialized")
	}
}
func TestFinalResponseAndClose(t *testing.T) {
	tr, p := connect(t, 1, nil)
	done := p.call(tr, "last")
	id := p.read().ID
	p.send(`{"id":%s,"result":{"Value":"last"}}`, id)
	_ = p.Close()
	select {
	case <-tr.Done():
	case <-p.ctx.Done():
		t.Fatal("disconnect not detected")
	}
	tr.Close()
	tr.Close()
	if n := tr.stream.(*countedStream).closes.Load(); n != 1 {
		t.Fatalf("Close called %d times", n)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestMissingTurnDoesNotFallBackToThread(t *testing.T) {
	tr, p := connect(t, 1, nil)
	if err := tr.Bind(Scope{"a", ""}, "thread"); err != nil {
		t.Fatal(err)
	}
	p.send(`{"method":"turn/completed","params":{"threadId":"a","turn":{}}}`)
	if _, err := tr.Next(p.ctx); err == nil || err == context.DeadlineExceeded {
		t.Fatalf("invalid turn accepted or stalled: %v", err)
	}
}
