package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/version-1/amida/internal/api"
	"github.com/version-1/amida/internal/cli"
	"github.com/version-1/amida/internal/codex"
	"github.com/version-1/amida/internal/project"
)

type routes struct {
	http.Handler
	stop func()
}

func handler(ctx context.Context, app *codex.Supervisor, assets fs.FS, access *api.Access, config Config) routes {
	router := chi.NewRouter()
	router.Use(access.Local)
	stop := api.RegisterWithCodex(router, access, config.OwnsRun, config.Projects, ctx, app)
	router.Get("/*", http.FileServerFS(assets).ServeHTTP)
	return routes{router, stop}
}

type Config struct {
	Projects project.Service
	Dir      string
	Instance uuid.UUID
	OwnsRun  api.OwnsResource
}

func Run(ctx context.Context, port uint16, assets fs.FS, out io.Writer, config Config) (result error) {
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return err
	}
	defer func() { _ = listener.Close() }()
	token := cli.NewToken()
	mask := new(project.Mask)
	mask.Add(token)
	config.Projects.Secrets = project.NewSecrets(config.Dir, project.OSKeychain{}, mask)
	logger := mask.Logger(os.Stderr)
	previous := slog.Default()
	slog.SetDefault(logger)
	defer slog.SetDefault(previous)
	dir := filepath.Join(config.Dir, "run")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, fmt.Sprintf("%d-*.token", listener.Addr().(*net.TCPAddr).Port))
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	_, writeErr := file.WriteString(token)
	if err := file.Close(); err != nil {
		return err
	}
	if writeErr != nil {
		return writeErr
	}
	if config.Projects.Store != nil && config.Instance != uuid.Nil {
		ctx = codex.WithApprovals(ctx, codex.NewApprovals(config.Projects.Store, mask, 30*time.Minute))
	}
	access := api.NewAccess(listener.Addr().String(), token, config.Instance)

	app := codex.NewSupervisorWithMask(mask)
	app.Start(ctx)
	defer func() { result = errors.Join(result, app.Stop()) }()

	h := handler(ctx, app, assets, access, config)
	defer h.stop()
	server := &http.Server{
		Handler:           h,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       time.Minute,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	if _, err := fmt.Fprintf(out, "http://%s\n", listener.Addr()); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()

	select {
	case err := <-done:
		_ = server.Close()
		return err
	case <-ctx.Done():
		// Stop dispatch before waiting for HTTP handlers to drain.
		h.stop()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return err
		}
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}
