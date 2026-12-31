package codex

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/codex/protocol/generated"
	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
)

const commandApproval = "item/commandExecution/requestApproval"
const fileApproval = "item/fileChange/requestApproval"
const permissionApproval = "item/permissions/requestApproval"

type turnKey struct {
	generation uint64
	Scope
}
type approvalOrigin struct {
	store.Approval
	ctx  context.Context
	wait func(int)
}
type pendingApproval struct {
	approvalOrigin
	connection context.Context
	answer     chan string
	done       chan struct{}
}
type Approvals struct {
	db      *store.Store
	mask    *project.Mask
	timeout time.Duration
	mu      sync.Mutex
	turns   map[turnKey]approvalOrigin
	bound   chan struct{}
	changed chan struct{}
	live    map[RequestKey]*pendingApproval
}

func NewApprovals(db *store.Store, mask *project.Mask, timeout time.Duration) *Approvals {
	return &Approvals{
		db: db, mask: mask, timeout: timeout,
		turns: make(map[turnKey]approvalOrigin), live: make(map[RequestKey]*pendingApproval),
		bound: make(chan struct{}), changed: make(chan struct{}),
	}
}

// Subscribe before reading the snapshot to avoid missing a concurrent update.
func (b *Approvals) Changed() <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.changed
}

func (b *Approvals) publish() {
	close(b.changed)
	b.changed = make(chan struct{})
}

func (b *Approvals) bind(key turnKey, o approvalOrigin) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.turns[key] = o
	close(b.bound)
	b.bound = make(chan struct{})
}

func (b *Approvals) finish(key turnKey, status string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.turns, key)
	for k, p := range b.live {
		if k.Generation == key.generation && p.ThreadID == key.ThreadID && p.TurnID == key.TurnID {
			b.close(k, status)
		}
	}
}

func (b *Approvals) Answer(ctx context.Context, instance uuid.UUID, id, decision string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, p := range b.live {
		if p.ID != id || p.InstanceID != instance || p.connection.Err() != nil || p.ctx.Err() != nil || !time.Now().Before(p.Deadline) {
			continue
		}
		ok, err := b.db.RecordApproval(ctx, instance, id, decision)
		if ok {
			b.publish()
			p.answer <- decision
		}
		return ok, err
	}
	return false, nil
}

// Only the accepting transaction wakes the original handler. Persisted decisions
// never feed a later handler, even when a child reuses the same JSON-RPC ID.
func (b *Approvals) close(k RequestKey, status string) {
	p := b.live[k]
	if p == nil {
		return
	}
	delete(b.live, k)
	close(p.done)
	if err := b.db.CloseApproval(context.Background(), p.ID, status); err != nil {
		slog.Error("closing approval", "error", err)
	}
	b.publish()
	if p.wait != nil {
		p.wait(-1)
	}
}

func (b *Approvals) resolve(g uint64, raw json.RawMessage) {
	var n generated.ServerRequestResolvedNotification
	if json.Unmarshal(raw, &n) != nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	k := RequestKey{g, string(n.RequestID)}
	if p := b.live[k]; p != nil && p.ThreadID == n.ThreadID {
		b.close(k, "resolved")
	}
}

type approvalParams struct {
	ThreadID           string          `json:"threadId"`
	TurnID             string          `json:"turnId"`
	ItemID             string          `json:"itemId"`
	Command            string          `json:"command,omitempty"`
	Reason             string          `json:"reason,omitempty"`
	GrantRoot          string          `json:"grantRoot,omitempty"`
	Cwd                string          `json:"cwd,omitempty"`
	Permissions        json.RawMessage `json:"permissions,omitempty"`
	AvailableDecisions json.RawMessage `json:"availableDecisions,omitempty"`
}

func choices(method string, v approvalParams) []string {
	if method == permissionApproval {
		var perms map[string]any
		if json.Unmarshal(v.Permissions, &perms) != nil || len(perms) == 0 {
			return nil
		}
		return []string{"accept", "decline"}
	}
	allowed := []string{"accept", "acceptForSession", "decline", "cancel"}
	if v.AvailableDecisions == nil {
		return allowed
	}
	var offered []json.RawMessage
	if json.Unmarshal(v.AvailableDecisions, &offered) != nil {
		return nil
	}
	var out []string
	for _, raw := range offered {
		var s string
		if json.Unmarshal(raw, &s) == nil && slices.Contains(allowed, s) && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

func (b *Approvals) register(ctx context.Context, r Request, v approvalParams) (*pendingApproval, error) {
	key := turnKey{r.Generation, Scope{v.ThreadID, v.TurnID}}
	// A request may overtake the caller binding the turn/start response.
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		b.mu.Lock()
		o, ok := b.turns[key]
		if ok {
			defer b.mu.Unlock()
			select {
			case <-r.resolved:
				return nil, context.Canceled
			default:
			}
			if ctx.Err() != nil || o.ctx.Err() != nil {
				return nil, context.Canceled
			}
			o.ID = uuid.NewString()
			o.Generation = r.Generation
			o.RequestID = r.ID
			o.Method = r.Method
			o.ThreadID = v.ThreadID
			o.TurnID = v.TurnID
			o.Choices = choices(r.Method, v)
			if len(o.Choices) == 0 {
				return nil, errors.New("unsupported approval")
			}
			v.AvailableDecisions = nil
			data, err := b.mask.Event(v)
			if err != nil {
				return nil, err
			}
			o.Operation = data
			o.Deadline = time.Now().Add(b.timeout)
			if err = b.db.SaveApproval(ctx, o.Approval); err != nil {
				return nil, err
			}
			p := &pendingApproval{o, ctx, make(chan string, 1), make(chan struct{})}
			b.live[r.RequestKey] = p
			b.publish()
			if p.wait != nil {
				p.wait(1)
			}
			return p, nil
		}
		bound := b.bound
		b.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-r.resolved:
			return nil, context.Canceled
		case <-timer.C:
			return nil, context.DeadlineExceeded
		case <-bound:
		}
	}
}

func (b *Approvals) handlers() map[string]Handler {
	return map[string]Handler{
		commandApproval:    b.handle,
		fileApproval:       b.handle,
		permissionApproval: b.handle,
		"serverRequest/resolved": func(_ context.Context, r Request) (any, *RPCError) {
			b.resolve(r.Generation, r.Params)
			return nil, nil
		},
	}
}

type approvalsKey struct{}

// WithApprovals binds the daemon’s approval service to its supervisor lifetime.
func WithApprovals(ctx context.Context, b *Approvals) context.Context {
	return context.WithValue(ctx, approvalsKey{}, b)
}

type waitKey struct{}

func WithApprovalWait(ctx context.Context, f func(int)) context.Context {
	return context.WithValue(ctx, waitKey{}, f)
}

func (b *Approvals) handle(ctx context.Context, r Request) (any, *RPCError) {
	var v approvalParams
	invalid := &RPCError{Code: -32602, Message: "Approval unavailable"}
	if json.Unmarshal(r.Params, &v) != nil || v.ThreadID == "" || v.TurnID == "" || v.ItemID == "" {
		return nil, invalid
	}
	p, err := b.register(ctx, r, v)
	if err != nil {
		return nil, invalid
	}
	go b.watch(r.RequestKey, p)
	select {
	case <-p.done:
		return nil, invalid
	case d := <-p.answer:
		if ctx.Err() != nil || p.ctx.Err() != nil || !time.Now().Before(p.Deadline) {
			return nil, invalid
		}
		if r.Method == permissionApproval {
			permissions := json.RawMessage("{}")
			if d == "accept" {
				permissions = v.Permissions
			}
			return generated.PermissionsRequestApprovalResponse{Permissions: permissions, Scope: json.RawMessage(`"turn"`)}, nil
		}
		return map[string]string{"decision": d}, nil
	}
}

func (b *Approvals) watch(k RequestKey, p *pendingApproval) {
	timer := time.NewTimer(time.Until(p.Deadline))
	defer timer.Stop()
	status := "expired"
	select {
	case <-p.done:
		return
	case <-p.connection.Done():
		status = "disconnected"
	case <-p.ctx.Done():
		status = "cancelled"
	case <-timer.C:
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.live[k] == p {
		b.close(k, status)
	}
}

func ApprovalWait(ctx context.Context) func(int) { f, _ := ctx.Value(waitKey{}).(func(int)); return f }
