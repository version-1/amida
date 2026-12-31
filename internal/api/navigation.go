package api

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/store"
)

func navigationError(w http.ResponseWriter) {
	writeJSON(w, 500, ApiError{Code: "navigation_unavailable", Message: "Cannot load navigation"})
}

// Only project display metadata. Never return bindings, file paths or wait payloads.
type graph struct {
	Nodes []struct {
		ID     string
		Action struct{ Inline *graph }
	}
}

func (g graph) visit(path string, add func(NavigationTargetKind, string, string)) {
	add(NavigationTargetKindGraph, path, path)
	for _, n := range g.Nodes {
		child := path + "/" + n.ID
		if n.Action.Inline != nil {
			n.Action.Inline.visit(child, add)
		}
	}
}

func (s server) GetNavigation(w http.ResponseWriter, r *http.Request, instance uuid.UUID, p GetNavigationParams) {
	if !s.allowed(w, r, instance) {
		return
	}
	targets := []NavigationTarget{}
	type identity struct {
		kind NavigationTargetKind
		id   string
	}
	seen := map[identity]bool{}
	err := s.service.Store.NavigationRuns(r.Context(), instance, func(snapshot store.NavigationRun) {
		for _, item := range runTargets(snapshot, p.Q) {
			if p.Q != nil {
				key := identity{item.Kind, item.Id}
				if seen[key] {
					continue
				}
				seen[key] = true
			}
			targets = append(targets, item)
		}
	})
	if err != nil {
		navigationError(w)
		return
	}
	writeJSON(w, 200, targets)
}

func runTargets(snapshot store.NavigationRun, q *string) []NavigationTarget {
	id := snapshot.ID
	var def struct {
		Name       string
		WorkflowID string
		Root       *graph
	}
	_ = json.Unmarshal(snapshot.Definition, &def)
	if def.Name == "" {
		def.Name = id
	}
	run := NavigationTarget{Kind: NavigationTargetKindRun, Id: id, Name: def.Name}
	var out []NavigationTarget
	if q == nil {
		if snapshot.Status == "failed" {
			run.Notice = new(Failed)
			return []NavigationTarget{run}
		}
		switch snapshot.Status {
		case "done", "succeeded", "cancelled", "canceled":
			return nil
		}
		for _, key := range slices.Sorted(maps.Keys(snapshot.Waits)) {
			if snapshot.Waits[key].Kind == "approval" {
				run.Notice = new(Approval)
				run.ApprovalId = &key
				out = append(out, run)
			}
		}
		return out
	}
	query := strings.ToLower(strings.TrimSpace(*q))
	add := func(kind NavigationTargetKind, key, name string) {
		if name != "" && strings.Contains(strings.ToLower(name+" "+key), query) {
			out = append(out, NavigationTarget{Kind: kind, Id: key, Name: name})
		}
	}
	add(run.Kind, id, run.Name)
	// Definitions without a persistent workflow ID belong to the run snapshot.
	if def.WorkflowID == "" {
		def.WorkflowID = id
	}
	add(NavigationTargetKindWorkflow, def.WorkflowID, def.Name)
	if def.Root != nil {
		def.Root.visit(id+"/root", add)
	}
	var successes []struct {
		Artifacts map[string]struct {
			ID string `json:"artifact_id"`
		}
	}
	if json.Unmarshal(snapshot.Successes, &successes) != nil {
		return out
	}
	for _, result := range successes {
		for _, name := range slices.Sorted(maps.Keys(result.Artifacts)) {
			if key := result.Artifacts[name].ID; key != "" {
				add(NavigationTargetKindArtifact, key, name)
			}
		}
	}
	return out
}
