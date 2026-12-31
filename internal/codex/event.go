package codex

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/version-1/amida/internal/codex/protocol/generated"
)

// An empty TurnID selects thread-wide notifications only.
type Scope struct{ ThreadID, TurnID string }
type Event struct {
	Generation uint64
	Scope
	AttemptID string
	Method    string
	Params    json.RawMessage
}

type eventQueue struct {
	mu       sync.Mutex
	bindings map[Scope]string
	held     map[Scope][]Event
	ready    []Event
	wake     chan struct{}
	changed  chan struct{}
}

func newEventQueue() eventQueue {
	return eventQueue{bindings: make(map[Scope]string), held: make(map[Scope][]Event), wake: make(chan struct{}, 1)}
}

// Bind releases only events matching this exact scope, in arrival order.
// Bind a thread-wide scope to a stable owner for the generation. Bind each
// turn separately to its attempt, including retries on the same thread.
// Global notifications require no binding.
func (t *Transport) Bind(scope Scope, attempt string) error {
	q := &t.events
	q.mu.Lock()
	defer q.mu.Unlock()
	if err := context.Cause(t.ctx); err != nil {
		return err
	}
	if scope.ThreadID == "" || attempt == "" {
		return errors.New("missing thread or attempt")
	}
	if prev := q.bindings[scope]; prev != "" && prev != attempt {
		return errors.New("scope already bound")
	}
	q.bindings[scope] = attempt
	for _, e := range q.held[scope] {
		q.enqueue(e)
	}
	delete(q.held, scope)
	return nil
}

func (t *Transport) notify(m message) error {
	if !generated.KnownNotification(m.Method) {
		t.logger.Warn("unknown codex notification", "method", m.Method)
		return nil
	}
	if m.Method == "serverRequest/resolved" {
		// Resolution can arrive before the request goroutine binds to its Turn.
		var n generated.ServerRequestResolvedNotification
		if err := json.Unmarshal(m.Params, &n); err != nil {
			return err
		}
		t.mu.Lock()
		if p, ok := t.serving[RequestKey{t.generation, string(n.RequestID)}]; ok && n.ThreadID != "" && p.thread == n.ThreadID {
			select {
			case <-p.resolved:
			default:
				close(p.resolved)
			}
		}
		t.mu.Unlock()
		if h := t.handlers[m.Method]; h != nil {
			_, _ = h(t.ctx, Request{RequestKey: RequestKey{Generation: t.generation}, Method: m.Method, Params: m.Params})
		}
	}
	thread, turn, err := generated.NotificationIDs(m.Method, m.Params)
	if err != nil {
		return err
	}
	if turn != "" && thread == "" {
		return errors.New("turn without thread")
	}
	e := Event{Generation: t.generation, Scope: Scope{thread, turn}, Method: m.Method, Params: m.Params}
	q := &t.events
	q.mu.Lock()
	defer q.mu.Unlock()
	if thread != "" && q.bindings[e.Scope] == "" {
		q.held[e.Scope] = append(q.held[e.Scope], e)
	} else {
		q.enqueue(e)
	}
	return nil
}

func (q *eventQueue) enqueue(e Event) {
	if q.changed != nil {
		close(q.changed)
		q.changed = nil
	}
	e.AttemptID = q.bindings[e.Scope]
	q.ready = append(q.ready, e)
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// Next is consumed by a single event dispatcher. Slow consumers never stall responses.
func (t *Transport) Next(ctx context.Context) (Event, error) {
	q := &t.events
	for {
		q.mu.Lock()
		if len(q.ready) > 0 {
			e := q.ready[0]
			q.ready[0] = Event{}
			q.ready = q.ready[1:]
			q.mu.Unlock()
			return e, nil
		}
		q.mu.Unlock()
		select {
		case <-ctx.Done():
			return Event{}, ctx.Err()
		case <-t.Done():
			return Event{}, context.Cause(t.ctx)
		case <-q.wake:
		}
	}
}
