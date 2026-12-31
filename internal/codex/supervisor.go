package codex

import (
	"context"
	"errors"
	"os/exec"
	"sync"
	"time"

	"github.com/version-1/amida/internal/project"
)

type Supervisor struct {
	mask      *project.Mask
	sessions  sync.Map // store.SessionKey -> completion channel
	mu        sync.Mutex
	status    Status
	transport *Transport
	pending   map[string]func() error
	cancel    context.CancelFunc
	done      chan struct{}
	stopped   bool
	saveErr   error
	command   func() *exec.Cmd
	delay     time.Duration
	Approvals *Approvals
}

func NewSupervisor() *Supervisor { return NewSupervisorWithMask(new(project.Mask)) }

func NewSupervisorWithMask(mask *project.Mask) *Supervisor {
	return &Supervisor{mask: mask,
		status:  Status{State: "idle"},
		command: func() *exec.Cmd { return exec.Command("codex", "app-server") },
		delay:   time.Second,
	}
}

// Status snapshots and their slices are immutable.
func (s *Supervisor) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

// Start also permits explicit recovery after exhausting the retry budget.
func (s *Supervisor) Start(parent context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || s.cancel != nil || s.saveErr != nil || parent.Err() != nil {
		return
	}
	if s.status.State == "idle" && s.Approvals == nil {
		s.Approvals, _ = parent.Value(approvalsKey{}).(*Approvals)
	}
	ctx, cancel := context.WithCancel(parent)
	s.cancel = cancel
	s.done = make(chan struct{})
	s.status = Status{State: "starting", Generation: s.status.Generation}
	go s.run(ctx)
}

func (s *Supervisor) Stop() error {
	s.mu.Lock()
	s.stopped = true
	done := s.done
	if s.cancel != nil {
		s.cancel()
	}
	s.mu.Unlock()
	if done != nil {
		<-done
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = Status{State: "stopped", Generation: s.status.Generation}
	return s.saveErr
}

// Acquire registers a durable checkpoint callback before the caller sends
// work. It must persist waiting_recovery without relying on the daemon context.
func (s *Supervisor) Acquire(attempt string, checkpoint func() error) (*Transport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || s.transport == nil || s.status.State != "ready" || attempt == "" || checkpoint == nil || s.pending[attempt] != nil {
		return nil, errors.New("codex attempt unavailable")
	}
	select {
	case <-s.transport.Done():
		return nil, errors.New("codex disconnected")
	default:
	}
	s.pending[attempt] = checkpoint
	return s.transport, nil
}

// Complete follows durable completion. Late completions cannot affect a new generation.
func (s *Supervisor) Complete(t *Transport, attempt string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.transport == t {
		delete(s.pending, attempt)
	}
}

func (s *Supervisor) run(ctx context.Context) {
	var unavailable *Status
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.cancel()
		s.cancel = nil
		if unavailable != nil {
			s.status = *unavailable
		} else {
			s.status.State = "manual"
		}
		close(s.done)
	}()
	failures := 0
	for ctx.Err() == nil {
		healthy, blocked, err := s.once(ctx)
		if blocked != nil {
			unavailable = blocked
			return
		}
		s.mu.Lock()
		s.saveErr = err
		s.status = Status{Generation: s.status.Generation, State: "backoff"}
		s.mu.Unlock()
		if healthy {
			failures = 0
		}
		failures++
		if err != nil || failures >= 5 {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(s.delay << (failures - 1)):
		}
	}
}

func (s *Supervisor) once(ctx context.Context) (healthy bool, unavailable *Status, saveError error) {
	s.mu.Lock()
	if s.stopped || ctx.Err() != nil {
		s.mu.Unlock()
		return false, nil, nil
	}
	s.status.State = "starting"
	cmd := s.command()
	pipes, err := launch(cmd)
	if err != nil {
		s.mu.Unlock()
		return false, nil, nil
	}
	s.status.Generation++
	if s.Approvals != nil {
		s.status.Generation = max(s.status.Generation, uint64(time.Now().UnixMicro()))
	}
	generation := s.status.Generation
	s.mu.Unlock()
	defer reap(cmd)
	t, status, err := connectProcess(ctx, pipes, generation, s.Approvals)
	if err != nil {
		return false, nil, nil
	}
	defer t.Close()
	started := time.Now()
	s.mu.Lock()
	if ctx.Err() != nil {
		s.mu.Unlock()
		return false, nil, nil
	}
	if status.State == "unavailable" {
		s.mu.Unlock()
		return false, &status, nil
	}
	s.transport, s.status = t, status
	s.pending = make(map[string]func() error)
	s.mu.Unlock()
	select {
	case <-ctx.Done():
	case <-t.Done():
	}
	s.mu.Lock()
	pending := s.pending
	s.pending, s.transport = nil, nil
	s.status = Status{Generation: generation, State: "disconnected"}
	s.mu.Unlock()
	var saveErr error
	for _, save := range pending {
		saveErr = errors.Join(saveErr, save())
	}
	return time.Since(started) >= time.Minute, nil, saveErr
}
