package project

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
)

// Mask is scoped to the daemon. Keep old patterns after rotation or
// revocation so that delayed diagnostics are still safe.
type Mask struct {
	mu       sync.RWMutex
	patterns []string
}

func (m *Mask) Add(value string) {
	if value == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !slices.Contains(m.patterns, value) {
		m.patterns = append(m.patterns, value)
		slices.SortFunc(m.patterns, func(a, b string) int { return len(b) - len(a) })
	}
}

const hidden = "[REDACTED]"

func (m *Mask) clean(s string) string {
	// encoding/json represents []byte as one base64 string, including
	// any prefix and suffix surrounding the secret.
	if raw, err := base64.StdEncoding.DecodeString(s); err == nil {
		for _, p := range m.patterns {
			if bytes.Contains(raw, []byte(p)) {
				return hidden
			}
		}
	}
	for _, p := range m.patterns {
		s = strings.ReplaceAll(s, p, hidden)
	}
	return s
}
func (m *Mask) scrub(v any) any {
	switch x := v.(type) {
	case string:
		return m.clean(x)
	case json.Number:
		if slices.Contains(m.patterns, x.String()) {
			return hidden
		}
	case []any:
		for i, val := range x {
			x[i] = m.scrub(val)
		}
	case map[string]any:
		out := make(map[string]any, len(x))
		for key, val := range x {
			switch strings.ToLower(key) {
			case "authorization", "cookie", "set-cookie", "password", "token", "secret", "access_token", "apikey", "api_key", "csrftoken":
				out[m.clean(key)] = hidden
			default:
				out[m.clean(key)] = m.scrub(val)
			}
		}
		return out
	}
	return v
}

var errOutput = errors.New("cannot encode safe output")

// Decode before masking so escaping and custom JSON encoders cannot bypass it.
func (m *Mask) sanitize(raw []byte) ([]byte, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var value any
	if d.Decode(&value) != nil || d.Decode(new(any)) != io.EOF {
		return nil, errOutput
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return json.Marshal(m.scrub(value))
}

func (m *Mask) Event(value any) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, errOutput
	}
	return m.sanitize(raw)
}

func (m *Mask) JSONLine(w io.Writer, value any) error {
	data, err := m.Event(value)
	if err != nil {
		return err
	}
	return writeLine(w, data)
}
func writeLine(w io.Writer, data []byte) error {
	if _, err := w.Write(append(data, '\n')); err != nil {
		return errOutput
	}
	return nil
}

// slog's JSON handler writes a complete record in one call, including
// attributes captured by With before a secret was resolved.
type logWriter struct {
	mask *Mask
	dst  io.Writer
}

func (w logWriter) Write(raw []byte) (int, error) {
	data, err := w.mask.sanitize(raw)
	if err != nil || writeLine(w.dst, data) != nil {
		return 0, errOutput
	}
	return len(raw), nil
}
func (m *Mask) Logger(dst io.Writer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(logWriter{m, dst}, nil))
}
