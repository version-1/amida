package codex

import (
	"context"
	"errors"
)

// Only expose the fields needed to select a model. Account details, including
// email and plan, must never be copied into daemon state.
type Model struct {
	ID      string
	Efforts []string
}

type Status struct {
	State         string
	Generation    uint64
	Authenticated bool
	RequiresAuth  bool
	Models        []Model
}

func probe(ctx context.Context, t *Transport) (Status, error) {
	var account struct {
		Account            *struct{ Type string }
		RequiresOpenAIAuth *bool
	}
	if err := t.Call(ctx, "account/read", struct{}{}, &account); err != nil {
		return Status{}, err
	}
	if account.RequiresOpenAIAuth == nil {
		return Status{}, errors.New("missing auth requirement")
	}
	s := Status{Generation: t.generation, State: "ready", RequiresAuth: *account.RequiresOpenAIAuth,
		Authenticated: account.Account != nil && account.Account.Type != ""}
	params := map[string]string{}
	seen := make(map[string]bool)
	for {
		var page struct {
			Data []struct {
				Model                     string
				SupportedReasoningEfforts []struct{ ReasoningEffort string }
			}
			NextCursor *string
		}
		if err := t.Call(ctx, "model/list", params, &page); err != nil {
			return Status{}, err
		}
		for _, entry := range page.Data {
			if entry.Model == "" {
				return Status{}, errors.New("missing model")
			}
			m := Model{ID: entry.Model, Efforts: []string{}}
			for _, effort := range entry.SupportedReasoningEfforts {
				m.Efforts = append(m.Efforts, effort.ReasoningEffort)
			}
			s.Models = append(s.Models, m)
		}
		if page.NextCursor == nil {
			break
		}
		cursor := *page.NextCursor
		if cursor == "" || seen[cursor] {
			return Status{}, errors.New("invalid model cursor")
		}
		seen[cursor] = true
		params["cursor"] = cursor
	}
	if len(s.Models) == 0 || s.RequiresAuth && !s.Authenticated {
		s.State = "unavailable"
	}
	return s, nil
}
