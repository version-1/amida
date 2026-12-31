package project

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/workflow"
)

const private = "fixture-PRIVATE-<value>"

type fakeKeys struct {
	values map[string]string
	err    error
	gets   int
}

func (k *fakeKeys) Set(service, name, value string) error {
	if k.err == nil {
		k.values[service+name] = value
	}
	return k.err
}
func (k *fakeKeys) Get(service, name string) (string, error) {
	k.gets++
	return k.values[service+name], k.err
}
func (k *fakeKeys) Delete(service, name string) error {
	if k.err == nil {
		delete(k.values, service+name)
	}
	return k.err
}

func TestSecretLifecycle(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	svc := service(t, home)
	keys := &fakeKeys{values: map[string]string{}}
	mask := new(Mask)
	vault := NewSecrets(home, keys, mask)
	if vault.Put(uuid.New(), "BIG", strings.Repeat("a", 2561)) != ErrInvalidSecret {
		t.Fatal("oversized secret accepted")
	}
	svc.Secrets = vault
	p, err := svc.Create(ctx, t.TempDir())
	check(t, err)
	other, err := svc.Create(ctx, t.TempDir())
	check(t, err)
	check(t, vault.Put(p.ID, "API_KEY", private))
	check(t, vault.Put(other.ID, "API_KEY", "other"))
	names, err := vault.List(p.ID)
	check(t, err)
	if !slices.Equal(names, []string{"API_KEY"}) || keys.gets != 0 {
		t.Fatal("list read values")
	}
	lookup := svc.Lookup(ctx, p.ID)
	if _, ok := lookup("API_KEY"); ok || keys.gets != 0 {
		t.Fatal("untrusted lookup")
	}
	_, err = svc.Trust(ctx, p.ID, true)
	check(t, err)
	values, err := workflow.NewValues("run", nil, nil, nil)
	check(t, err)
	definition := workflow.Bindings{"header": map[string]any{"secret": "API_KEY"}}
	input, err := values.NodeInput(definition, nil, lookup)
	check(t, err)
	snapshot, err := json.Marshal(definition)
	check(t, err)
	if input["header"] != private || string(snapshot) != `{"header":{"secret":"API_KEY"}}` {
		t.Fatal("reference changed")
	}
	keys.err = errors.New(private)
	for _, err := range []error{vault.Put(p.ID, "NEW", private), vault.Revoke(p.ID, "API_KEY")} {
		if err != ErrSecret {
			t.Fatal("unsafe keychain error")
		}
	}
	if got, ok := lookup("API_KEY"); ok || got != "" {
		t.Fatal("fallback value")
	}
	names, err = vault.List(p.ID)
	check(t, err)
	if !slices.Equal(names, []string{"API_KEY"}) {
		t.Fatal(names)
	}
	keys.err = nil
	check(t, vault.Revoke(p.ID, "API_KEY"))
	if _, ok := lookup("API_KEY"); ok || len(keys.values) != 1 {
		t.Fatal("revocation failed")
	}
	check(t, filepath.WalkDir(home, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		if bytes.Contains(raw, []byte(private)) {
			t.Fatal("plaintext on disk")
		}
		return err
	}))
}

func TestMaskOutputs(t *testing.T) {
	var logs, lines bytes.Buffer
	m := new(Mask)
	logger := m.Logger(&logs).With("late", private)
	m.Add(private)
	data, err := m.Event([]byte("x" + private))
	check(t, err)
	if string(data) != `"[REDACTED]"` {
		t.Fatal("encoded bytes leaked")
	}
	nested := map[string]any{"list": []any{map[string]string{"note": "prefix " + private, "authorization": "unknown"}}, "ok": "visible", private: private}
	logger.Error("failed "+private, slog.Group("request", "error", errors.New(private), "data", nested))
	check(t, m.JSONLine(&lines, nested))
	event, err := m.Event(nested)
	check(t, err)
	for _, raw := range [][]byte{logs.Bytes(), lines.Bytes(), event} {
		if !json.Valid(raw) || strings.Contains(string(raw), "PRIVATE") || bytes.Contains(raw, []byte("unknown")) || !bytes.Contains(raw, []byte("visible")) || !bytes.Contains(raw, []byte(hidden)) {
			t.Fatal("unsafe output")
		}
	}
	if nested[private] != private {
		t.Fatal("mutated input")
	}
	if _, err := m.Event(json.RawMessage(private)); err != errOutput {
		t.Fatal("unsafe encoding error")
	}
}
