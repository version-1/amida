package store

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"

	"github.com/pressly/goose/v3"
	"github.com/version-1/amida/migrations"
	_ "modernc.org/sqlite"
)

type Store struct {
	db  *sql.DB
	dir string
}

// DataDir is the daemon-owned directory containing this database.
func (s *Store) DataDir() string { return s.dir }

// Open prepares the daemon's data directory before accepting requests.
func Open(ctx context.Context, dir string) (*Store, error) {
	return open(ctx, dir, migrations.Files)
}

func open(ctx context.Context, dir string, files fs.FS) (*Store, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	uri := url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(dir, "amida.db"))}
	params := url.Values{"_pragma": {"busy_timeout(5000)", "foreign_keys(ON)"}}
	uri.RawQuery = params.Encode()
	conn, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	conn.SetMaxOpenConns(1)
	if err := initialize(ctx, conn, files); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("initialize amida.db: %w", err)
	}
	return &Store{db: conn, dir: dir}, nil
}

func initialize(ctx context.Context, conn *sql.DB, files fs.FS) error {
	var mode string
	if err := conn.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
		return err
	}
	if mode != "wal" {
		return fmt.Errorf("expected WAL, got %q", mode)
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, conn, files)
	if err != nil {
		return err
	}
	_, err = provider.Up(ctx)
	return err
}

func (s *Store) Close() error { return s.db.Close() }
