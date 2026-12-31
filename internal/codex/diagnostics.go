package codex

import (
	"context"
	"encoding/json"
	"time"

	"github.com/version-1/amida/internal/codex/protocol/generated"
	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
)

type Diagnostics struct {
	Key         store.RunKey
	Graph, Node string
	mask        *project.Mask
	db          *store.Store
	attempt     string
	usage       store.Usage
	cursor      int64
}

// Use the daemon mask across retries and resumed threads, including rotated values.
func (s *Supervisor) Diagnostics(key store.RunKey, graph, node string, secrets map[string]string) *Diagnostics {
	for _, value := range secrets {
		s.mask.Add(value)
		// Prompt text embeds input as JSON.
		encoded, _ := json.Marshal(value)
		s.mask.Add(string(encoded[1 : len(encoded)-1]))
	}
	return &Diagnostics{Key: key, Graph: graph, Node: node, mask: s.mask}
}

func (d *Diagnostics) begin(ctx context.Context, db *store.Store, r TurnRequest) error {
	d.db, d.attempt = db, r.AttemptID
	if err := db.BeginHistory(ctx, d.Key, d.Graph, d.Node, d.attempt); err != nil {
		return err
	}
	return d.line(ctx, "turn/input", r.Input)
}

func (d *Diagnostics) line(ctx context.Context, method string, value any) error {
	data, err := d.mask.Event(map[string]any{"at": time.Now().UTC(), "method": method, "data": value})
	if err != nil {
		return err
	}
	return d.db.AppendMaskedLine(ctx, d.attempt, data)
}

// Called only after matching the dispatcher's generation, scope and attempt.
// Ignore streaming deltas: secrets can span multiple fragments.
func (d *Diagnostics) Record(ctx context.Context, e Event) error {
	thread, turn, err := generated.NotificationIDs(e.Method, e.Params)
	if err != nil || thread != e.ThreadID || turn != e.TurnID || turn == "" || e.AttemptID != d.attempt {
		return nil
	}
	switch e.Method {
	case "thread/tokenUsage/updated":
		var p struct {
			TokenUsage struct {
				Total struct{ TotalTokens *int64 }
				Last  store.Usage
			}
		}
		if json.Unmarshal(e.Params, &p) != nil {
			return nil
		}
		u := p.TokenUsage
		// Thread totals identify duplicate notifications, never charge them to this Turn.
		if u.Total.TotalTokens == nil || *u.Total.TotalTokens <= d.cursor {
			return nil
		}
		next := store.Usage{
			Input:     addCount(d.usage.Input, u.Last.Input, d.cursor == 0),
			Output:    addCount(d.usage.Output, u.Last.Output, d.cursor == 0),
			Cached:    addCount(d.usage.Cached, u.Last.Cached, d.cursor == 0),
			Reasoning: addCount(d.usage.Reasoning, u.Last.Reasoning, d.cursor == 0),
		}
		if err := d.db.SaveUsage(ctx, d.attempt, next); err != nil {
			return err
		}
		d.cursor, d.usage = *u.Total.TotalTokens, next
	case "item/completed", "turn/completed", "error":
		return d.line(ctx, e.Method, e.Params)
	}
	return nil
}

func addCount(prev, last *int64, first bool) *int64 {
	if last == nil || *last < 0 || !first && prev == nil {
		return nil
	}
	if first {
		return last
	}
	n := *prev + *last
	if n < 0 {
		return nil
	}
	return &n
}

func (d *Diagnostics) Finish(ctx context.Context, status, failure string) error {
	return d.db.EndHistory(ctx, d.attempt, status, failure)
}
