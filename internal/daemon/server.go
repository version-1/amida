package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/version-1/amida/internal/api"
	"github.com/version-1/amida/internal/codex"
)

func handler(ctx context.Context, assets fs.FS, app *codex.Supervisor) http.Handler {
	router := chi.NewRouter()
	api.RegisterWithCodex(router, ctx, app)
	router.Get("/*", http.FileServerFS(assets).ServeHTTP)
	return router
}

func Run(ctx context.Context, port uint16, assets fs.FS, out io.Writer) (result error) {
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return err
	}
	defer func() { _ = listener.Close() }()
	app := codex.NewSupervisor()
	app.Start(ctx)
	defer func() { result = errors.Join(result, app.Stop()) }()

	server := &http.Server{
		Handler:           handler(ctx, assets, app),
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
