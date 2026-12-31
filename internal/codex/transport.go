// Package codex multiplexes one generation of Codex app-server stdio.
//
//go:generate node protocol/generate.mjs
package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"strconv"
	"sync"

	"github.com/version-1/amida/internal/codex/protocol/generated"
)

type RPCError generated.JSONRPCErrorError

func (e *RPCError) Error() string { return fmt.Sprintf("codex RPC %d: %s", e.Code, e.Message) }

type RequestKey struct {
	Generation uint64
	// ID is the JSON representation, distinguishing 1 from "1".
	ID string
}
type Request struct {
	RequestKey
	Method   string
	Params   json.RawMessage
	resolved <-chan struct{}
}

type servingRequest struct {
	thread   string
	resolved chan struct{}
}

// Handler must respect cancellation when the connection closes.
type Handler func(context.Context, Request) (any, *RPCError)

type message struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *RPCError       `json:"error,omitempty"`
}

type write struct {
	data []byte
	done chan struct{}
}

type Transport struct {
	generation uint64
	stream     io.ReadWriteCloser
	handlers   map[string]Handler
	logger     *slog.Logger
	ctx        context.Context
	cancel     context.CancelCauseFunc
	writes     chan write
	events     eventQueue

	closeOnce sync.Once
	mu        sync.Mutex
	next      uint64
	pending   map[RequestKey]chan message
	serving   map[RequestKey]servingRequest
}

// Open takes ownership of stream. Close must interrupt both Read and Write.
// The caller supplies a new generation for each process. ctx bounds initialization.
func Open(ctx context.Context, stream io.ReadWriteCloser, generation uint64, info generated.ClientInfo, handlers map[string]Handler, logger *slog.Logger) (*Transport, error) {
	lifetime, cancel := context.WithCancelCause(context.Background())
	if logger == nil {
		logger = slog.Default()
	}
	t := &Transport{generation: generation, stream: stream, handlers: maps.Clone(handlers), logger: logger,
		ctx: lifetime, cancel: cancel, writes: make(chan write), events: newEventQueue(),
		pending: make(map[RequestKey]chan message), serving: make(map[RequestKey]servingRequest)}
	go t.writeLoop()
	go t.readLoop()
	var result generated.InitializeResponse
	err := t.Call(ctx, "initialize", generated.InitializeParams{ClientInfo: info}, &result)
	if err == nil && result.UserAgent == "" {
		err = errors.New("invalid initialize response")
	}
	if err == nil {
		err = t.send(ctx, message{Method: "initialized"})
	}
	if err != nil {
		t.Close()
		return nil, err
	}
	return t, nil
}

func (t *Transport) Close()                { t.stop(io.ErrClosedPipe) }
func (t *Transport) Done() <-chan struct{} { return t.ctx.Done() }
func (t *Transport) stop(err error) {
	t.closeOnce.Do(func() { t.cancel(err); _ = t.stream.Close() })
}

func (t *Transport) Call(ctx context.Context, method string, params, result any) error {
	data, err := json.Marshal(params)
	if err != nil {
		return err
	}
	reply := make(chan message, 1)
	t.mu.Lock()
	t.next++
	key := RequestKey{t.generation, strconv.FormatUint(t.next, 10)}
	t.pending[key] = reply
	t.mu.Unlock()
	defer func() { t.mu.Lock(); delete(t.pending, key); t.mu.Unlock() }()
	err = t.send(ctx, message{Method: method, Params: data, ID: json.RawMessage(key.ID)})
	var m message
	if err == nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.Done():
			err = context.Cause(t.ctx)
		case m = <-reply:
		}
	}
	if err != nil {
		// A final response can arrive before the writer wakes up or EOF is observed.
		select {
		case m = <-reply:
		default:
			return err
		}
	}
	if m.Error != nil {
		return m.Error
	}
	if result == nil {
		return nil
	}
	return json.Unmarshal(m.Result, result)
}

func (t *Transport) send(ctx context.Context, m message) error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	w := write{append(data, '\n'), make(chan struct{})}
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.Done():
		return context.Cause(t.ctx)
	case t.writes <- w:
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.Done():
		return context.Cause(t.ctx)
	case <-w.done:
		return nil
	}
}

func (t *Transport) writeLoop() {
	for {
		select {
		case <-t.Done():
			return
		case w := <-t.writes:
			n, err := t.stream.Write(w.data)
			if err == nil && n != len(w.data) {
				err = io.ErrShortWrite
			}
			if err != nil {
				t.stop(err)
				return
			}
			close(w.done)
		}
	}
}

func (t *Transport) readLoop() {
	r := bufio.NewReader(t.stream)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			t.stop(err)
			return
		}
		var m message
		if err := json.Unmarshal(line, &m); err != nil {
			t.stop(err)
			return
		}
		if m.ID == nil {
			if err := t.notify(m); err != nil {
				t.stop(err)
				return
			}
			continue
		}
		key := RequestKey{t.generation, string(m.ID)}
		if m.Method != "" {
			t.mu.Lock()
			_, duplicate := t.serving[key]
			var scope struct{ ThreadID string }
			_ = json.Unmarshal(m.Params, &scope)
			pending := servingRequest{scope.ThreadID, make(chan struct{})}
			t.serving[key] = pending
			t.mu.Unlock()
			if duplicate {
				t.stop(errors.New("duplicate active server request ID"))
				return
			}
			go t.serve(key, m, pending.resolved)
			continue
		}
		t.mu.Lock()
		ch := t.pending[key]
		delete(t.pending, key)
		t.mu.Unlock()
		if ch != nil {
			ch <- m
		}
	}
}

func (t *Transport) serve(key RequestKey, m message, resolved <-chan struct{}) {
	defer func() { t.mu.Lock(); delete(t.serving, key); t.mu.Unlock() }()
	reply := message{ID: m.ID}
	handler := t.handlers[m.Method]
	if handler == nil || !generated.KnownServerRequest(m.Method) {
		reply.Error = &RPCError{Code: -32601, Message: "Method not found"}
	} else {
		result, rpcErr := handler(t.ctx, Request{key, m.Method, m.Params, resolved})
		reply.Error = rpcErr
		if rpcErr == nil {
			data, err := json.Marshal(result)
			if err != nil {
				reply.Error = &RPCError{Code: -32603, Message: "Invalid handler result"}
			} else {
				reply.Result = data
			}
		}
	}
	select {
	case <-resolved:
		return
	default:
	}
	if err := t.send(t.ctx, reply); err != nil {
		t.stop(err)
	}
}
