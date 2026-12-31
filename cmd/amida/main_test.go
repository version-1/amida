package main

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestBinaryRestart(t *testing.T) {
	binary := os.Getenv("AMIDA_BINARY")
	if binary == "" {
		t.Skip("make test-go builds and supplies the binary")
	}
	// Keep the executable away from the checkout and any sibling assets.
	data, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	binary = t.TempDir() + "/amida"
	if err := os.WriteFile(binary, data, 0o700); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	port := "0"
	for _, signal := range []os.Signal{syscall.SIGTERM, os.Interrupt} {
		port = serveOnce(t, binary, home, port, signal)
		if _, err := os.Stat(filepath.Join(home, ".amida", "amida.db")); err != nil {
			t.Fatal(err)
		}
	}
}

func serveOnce(t *testing.T, binary, home, port string, signal os.Signal) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "--port", port)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "PATH=" + home}
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	base := strings.TrimSpace(line)
	addr, err := url.Parse(base)
	if err != nil || addr.Hostname() != "127.0.0.1" || addr.Port() == "" || (port != "0" && addr.Port() != port) {
		t.Fatalf("unexpected address: %s", base)
	}

	client := &http.Client{Timeout: 3 * time.Second}
	defer client.CloseIdleConnections()
	get := func(path string) string {
		t.Helper()
		res, err := client.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		body, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("%s: %s, %v", path, res.Status, err)
		}
		return string(body)
	}
	html := get("/")
	if !strings.Contains(html, `<div id="root">`) {
		t.Fatal("missing React root")
	}
	for _, ext := range []string{"js", "css"} {
		asset := regexp.MustCompile(`/assets/[^"]+\.` + ext).FindString(html)
		if asset == "" || get(asset) == "" {
			t.Fatalf("missing %s bundle", ext)
		}
	}
	if got := get("/api/v1/health"); got != `{"status":"ok"}` {
		t.Fatalf("health: %s", got)
	}
	if err := cmd.Process.Signal(signal); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	return addr.Port()
}
