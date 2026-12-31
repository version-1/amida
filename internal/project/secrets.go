package project

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/workflow"
	"github.com/zalando/go-keyring"
)

var (
	ErrSecret        = errors.New("secret unavailable")
	ErrInvalidSecret = errors.New("invalid secret")
	secretName       = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_-]{0,119}$")
)

type Keychain interface {
	Set(service, name, value string) error
	Get(service, name string) (string, error)
	Delete(service, name string) error
}

type OSKeychain struct{}

func account(name string) string { return hex.EncodeToString([]byte(name)) }
func (OSKeychain) Set(service, name, value string) error {
	return keyring.Set(service, account(name), value)
}
func (OSKeychain) Get(service, name string) (string, error) {
	return keyring.Get(service, account(name))
}
func (OSKeychain) Delete(service, name string) error { return keyring.Delete(service, account(name)) }

// Only reference names are indexed on disk. Hex preserves case on macOS.
type Secrets struct {
	mu   sync.Mutex
	dir  string
	keys Keychain
	mask *Mask
}

// OutputMask shares the daemon's redaction rules with API responses.
func (s *Secrets) OutputMask() *Mask {
	if s == nil || s.mask == nil {
		return new(Mask)
	}
	return s.mask
}

func NewSecrets(home string, keys Keychain, mask *Mask) *Secrets {
	return &Secrets{dir: filepath.Join(home, "secrets"), keys: keys, mask: mask}
}

func (s *Secrets) index(id uuid.UUID) string { return filepath.Join(s.dir, id.String()) }
func (s *Secrets) marker(id uuid.UUID, name string) string {
	return filepath.Join(s.index(id), account(name))
}
func namespace(id uuid.UUID) string { return "amida." + id.String() }

func (s *Secrets) List(id uuid.UUID) ([]string, error) {
	if s == nil || id == uuid.Nil {
		return nil, ErrSecret
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	names := []string{}
	entries, err := os.ReadDir(s.index(id))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, ErrSecret
	}
	for _, entry := range entries {
		name, err := hex.DecodeString(entry.Name())
		if err != nil || !entry.IsDir() || !secretName.Match(name) {
			return nil, ErrSecret
		}
		names = append(names, string(name))
	}
	slices.Sort(names)
	return names, nil
}

func (s *Secrets) Put(id uuid.UUID, name, value string) error {
	if s == nil || id == uuid.Nil || s.keys == nil || s.mask == nil {
		return ErrSecret
	}
	// Leave room for the encoded account and base64 value in security -i.
	if !secretName.MatchString(name) || value == "" || len(value) > 2560 {
		return ErrInvalidSecret
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mask.Add(value)
	if os.MkdirAll(s.index(id), 0700) != nil {
		return ErrSecret
	}
	marker := s.marker(id, name)
	err := os.Mkdir(marker, 0700)
	if err != nil && !errors.Is(err, os.ErrExist) {
		return ErrSecret
	}
	if s.keys.Set(namespace(id), name, value) != nil {
		if err == nil {
			_ = os.Remove(marker)
		}
		return ErrSecret
	}
	return nil
}

func (s *Secrets) Revoke(id uuid.UUID, name string) error {
	if s == nil || id == uuid.Nil || s.keys == nil {
		return ErrSecret
	}
	if !secretName.MatchString(name) {
		return ErrInvalidSecret
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.keys.Delete(namespace(id), name); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return ErrSecret
	}
	if err := os.Remove(s.marker(id, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ErrSecret
	}
	return nil
}

// Lookup rechecks trust and the keychain for each execution, never caching
// a resolved value for future runs.
func (s Service) Lookup(ctx context.Context, id uuid.UUID) workflow.SecretLookup {
	return func(name string) (string, bool) {
		v := s.Secrets
		if v == nil || v.keys == nil || v.mask == nil || s.Store == nil || id == uuid.Nil || !secretName.MatchString(name) {
			return "", false
		}
		if _, err := s.ForExecution(ctx, id); err != nil {
			return "", false
		}
		v.mu.Lock()
		defer v.mu.Unlock()
		info, err := os.Stat(v.marker(id, name))
		if err != nil || !info.IsDir() {
			return "", false
		}
		value, err := v.keys.Get(namespace(id), name)
		if err != nil || value == "" {
			return "", false
		}
		v.mask.Add(value)
		return value, true
	}
}
