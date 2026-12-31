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
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/version-1/amida/internal/cli"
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
	files, err := filepath.Glob(filepath.Join(home, ".amida", "run", addr.Port()+"-*.token"))
	if err != nil || len(files) != 1 {
		t.Fatalf("expected one daemon token, got %d (%v)", len(files), err)
	}
	info, err := os.Stat(files[0])
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("daemon token must be private")
	}
	token, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	number, err := strconv.ParseUint(addr.Port(), 10, 16)
	if err != nil {
		t.Fatal(err)
	}
	local := cli.Client{Port: uint16(number), Token: string(token)}
	response, err := local.Do(ctx, "GET", "/api/v1/workflows", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	// The token authenticates, but no Instance was selected at startup.
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("unscoped request: %s", response.Status)
	}
	if err := cmd.Process.Signal(signal); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(files[0]); !os.IsNotExist(err) {
		t.Fatal("daemon token survived shutdown")
	}
	return addr.Port()
}
