package engine

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/action"
	"github.com/version-1/amida/internal/workflow"
)

func onlyRequest(t *testing.T, s *Scheduler) HumanRequest {
	t.Helper()
	items, err := s.HumanRequests(t.Context())
	checkScheduler(t, err)
	if len(items) != 1 {
		t.Fatalf("requests: %+v", items)
	}
	return items[0]
}

func TestHumanRestartAndRoute(t *testing.T) {
	for _, approved := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			g := Graph{Nodes: map[string]Node{"start": edges("ask", "other"), "other": {}, "yes": {}, "no": {}}}
			ask := Node{Human: &action.Human{Prompt: "Release?"}, WaitTimeout: time.Minute}
			for name, value := range map[string]bool{"yes": true, "no": false} {
				ask.Edges = append(ask.Edges, Edge{To: name, Condition: &workflow.Condition{Ref: "${nodes.ask.output.approved}", Op: "eq", Value: value}})
			}
			g.Nodes["ask"] = ask
			s, reopen := persistentScheduler(t, g)
			s.Fork = func(context.Context, string, string, int) ([]string, error) { return []string{"left", "right"}, nil }
			s.Execute = func(context.Context, Dispatch) Response { return Response{} }
			runUntilIdle(t, s)
			req := onlyRequest(t, s)
			if req.Prompt != "Release?" || req.Deadline == nil || time.Until(*req.Deadline) != time.Minute {
				t.Fatal(req)
			}
			if successes := savedGraph(t, s).State.Successes; len(successes) != 2 || successes[1].NodeID != "other" {
				t.Fatal(successes)
			}
			time.Sleep(time.Second)
			reopen()
			restored := onlyRequest(t, s)
			if restored.ID != req.ID || !restored.Deadline.Equal(*req.Deadline) {
				t.Fatal(restored)
			}
			s.Inbox = NewHumanInbox()
			done := make(chan error, 1)
			go func() { done <- s.Run(t.Context(), nil) }()
			if err := s.Inbox.Respond(t.Context(), uuid.New(), true); !errors.Is(err, ErrNotPending) {
				t.Fatal(err)
			}
			checkScheduler(t, s.Inbox.Respond(t.Context(), req.ID, approved))
			if err := s.Inbox.Respond(t.Context(), req.ID, !approved); !errors.Is(err, ErrNotPending) {
				t.Fatal(err)
			}
			checkScheduler(t, <-done)
			final := savedGraph(t, s)
			want := map[bool]string{true: "yes", false: "no"}[approved]
			if final.Outcome() != Succeeded || len(final.State.Successes) != 4 || final.State.Successes[3].NodeID != want {
				t.Fatal(final)
			}
		})
	}
}

func TestHumanDeadline(t *testing.T) {
	for _, delay := range []time.Duration{time.Second - time.Nanosecond, time.Second, time.Second + 1} {
		synctest.Test(t, func(t *testing.T) {
			s, reopen := persistentScheduler(t, Graph{Nodes: map[string]Node{"start": {Human: &action.Human{Prompt: "Proceed?"}, WaitTimeout: time.Second}}})
			s.Execute = func(context.Context, Dispatch) Response { panic("unexpected worker") }
			runUntilIdle(t, s)
			req := onlyRequest(t, s)
			reopen()
			s.Inbox = NewHumanInbox()
			done := make(chan error, 1)
			go func() { done <- s.Run(t.Context(), nil) }()
			time.Sleep(delay)
			err := s.Inbox.Respond(t.Context(), req.ID, false)
			checkScheduler(t, <-done)
			final := savedGraph(t, s)
			if delay < time.Second {
				if err != nil || final.Outcome() != Succeeded {
					t.Fatal(err, final)
				}
			} else if !errors.Is(err, ErrNotPending) || final.Outcome() != Failed || final.State.Run.Attempts[0].Error != WaitTimeout || snapshot(t, *s).Attempts["run/1"][0].Status != "failed" {
				t.Fatal(err, final)
			}
		})
	}
}

func TestHumanInvalidOutputAndConcurrentReplies(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		schema, err := workflow.CompileSchema(map[string]any{"const": map[string]any{"approved": true}})
		checkScheduler(t, err)
		s, _ := persistentScheduler(t, Graph{Nodes: map[string]Node{"start": {Human: &action.Human{Prompt: "Proceed?"}, Output: schema}}})
		s.Inbox = NewHumanInbox()
		s.Execute = func(context.Context, Dispatch) Response { panic("unexpected worker") }
		done := make(chan error, 1)
		go func() { done <- s.Run(t.Context(), nil) }()
		synctest.Wait()
		req := onlyRequest(t, s)
		pos := snapshot(t, *s).Position
		if err := s.Inbox.Respond(t.Context(), req.ID, false); !errors.Is(err, workflow.ErrInvalid) || snapshot(t, *s).Position != pos {
			t.Fatal(err)
		}
		replies := make(chan error, 2)
		for range 2 {
			go func() { replies <- s.Inbox.Respond(t.Context(), req.ID, true) }()
		}
		a, b := <-replies, <-replies
		if a != nil {
			a, b = b, a
		}
		if a != nil || !errors.Is(b, ErrNotPending) {
			t.Fatal(a, b)
		}
		checkScheduler(t, <-done)
		if snapshot(t, *s).Position != pos+1 {
			t.Fatal("duplicate commit")
		}
	})
}

func TestHumanTextConcurrentReplies(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ask := Node{Human: &action.Human{Prompt: "Name?", Input: &action.HumanInput{Type: "text", MaxLength: 3}},
			Edges: []Edge{{To: "next", Condition: &workflow.Condition{Ref: "${nodes.start.output.value}", Op: "eq", Value: "abc"}}}}
		s, _ := persistentScheduler(t, Graph{Nodes: map[string]Node{"start": ask, "next": {}}})
		s.Inbox = NewHumanInbox()
		s.Execute = func(context.Context, Dispatch) Response { return Response{} }
		done := make(chan error, 1)
		go func() { done <- s.Run(t.Context(), nil) }()
		synctest.Wait()
		req := onlyRequest(t, s)
		pos := snapshot(t, *s).Position
		for _, value := range []string{"", "　", "abcd"} {
			if err := s.Inbox.Reply(t.Context(), req.ID, action.HumanResponse{Value: &value}); !errors.Is(err, workflow.ErrInvalid) || snapshot(t, *s).Position != pos {
				t.Fatal(value, err)
			}
		}
		replies := make(chan error, 2)
		for range 2 {
			go func() {
				value := "abc"
				replies <- s.Inbox.Reply(t.Context(), req.ID, action.HumanResponse{Value: &value})
			}()
		}
		a, b := <-replies, <-replies
		if a != nil {
			a, b = b, a
		}
		if a != nil || !errors.Is(b, ErrNotPending) {
			t.Fatal(a, b)
		}
		checkScheduler(t, <-done)
		g := savedGraph(t, s)
		if g.Outcome() != Succeeded || len(g.State.Successes) != 2 || g.State.Successes[1].NodeID != "next" {
			t.Fatal(g)
		}
	})
}

func TestInvalidHumanRequest(t *testing.T) {
	schema, err := workflow.CompileSchema(map[string]any{"required": []any{"topic"}})
	checkScheduler(t, err)
	for _, n := range []Node{
		{Human: &action.Human{Prompt: "  "}},
		{Human: &action.Human{Prompt: "Name?", Input: &action.HumanInput{Type: "number", MaxLength: 1}}},
		{Human: &action.Human{Prompt: "Name?", Input: &action.HumanInput{Type: "text"}}},
		{Human: &action.Human{Prompt: "Name?", Input: &action.HumanInput{Type: "text", MaxLength: 1025}}},
		{Human: &action.Human{Prompt: "Approve?"}, InputSchema: schema},
	} {
		s, _ := persistentScheduler(t, Graph{Nodes: map[string]Node{"start": n}})
		s.Execute = func(context.Context, Dispatch) Response { panic("unexpected worker") }
		checkScheduler(t, s.Run(t.Context(), nil))
		g := savedGraph(t, s)
		if g.Outcome() != Failed || g.State.Run.Attempts[0].Error != Validation || len(snapshot(t, *s).State.Waits) != 0 {
			t.Fatal(g)
		}
	}
}
