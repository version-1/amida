package action_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
	"github.com/version-1/amida/internal/action"
	"github.com/version-1/amida/internal/api"
	"github.com/version-1/amida/internal/cli"
	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
)

func TestApprovalClients(t *testing.T) {
	db, a, s := action.ApprovalFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	a.Turn.Cwd = "/approval"
	a.Turn.AttemptID = "active"
	turn, err := a.Start(ctx, s, db, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	server := httptest.NewUnstartedServer(router)
	api.RegisterWithCodex(router, api.NewAccess(server.Listener.Addr().String(), "token", a.InstanceID), nil, project.Service{Store: db}, ctx, s)
	server.Start()
	defer server.Close()
	client := cli.Client{Port: uint16(server.Listener.Addr().(*net.TCPAddr).Port), Token: "token"}
	stream, err := client.Do(ctx, "GET", "/api/v1/approvals/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Body.Close() }()
	scan := bufio.NewScanner(stream.Body)
	read := func(status string) store.Approval {
		t.Helper()
		for scan.Scan() {
			data, ok := strings.CutPrefix(scan.Text(), "data: ")
			if !ok {
				continue
			}
			if strings.Contains(data, "private-value") {
				t.Fatal("unmasked approval")
			}
			var list []store.Approval
			if err := json.Unmarshal([]byte(data), &list); err != nil {
				t.Fatal(err)
			}
			if len(list) == 1 && list[0].Status == status {
				return list[0]
			}
		}
		t.Fatalf("missing %s: %v", status, scan.Err())
		return store.Approval{}
	}
	req := read("waiting_approval")
	if req.NodeID != a.NodeRunID || req.TurnID != turn.TurnID || !bytes.Contains(req.Operation, []byte("[REDACTED]")) {
		t.Fatal(req)
	}
	if ok, err := s.Approvals.Answer(ctx, uuid.New(), req.ID, "accept"); ok || err != nil {
		t.Fatal(ok, err)
	}
	post := func(c cli.Client, decision string) int {
		resp, err := c.Do(ctx, "POST", "/api/v1/approvals/"+req.ID, strings.NewReader(`{"decision":"`+decision+`"}`))
		if err != nil {
			t.Error(err)
			return 0
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	bad := client
	bad.Token = "wrong"
	if post(bad, "accept") != 401 || post(client, "acceptForSession") != 409 {
		t.Fatal("unauthorized decision")
	}
	answers := make(chan int, 2)
	for range 2 {
		go func(c cli.Client) { answers <- post(c, "accept") }(client)
	}
	x, y := <-answers, <-answers
	if min(x, y) != 202 || max(x, y) != 409 {
		t.Fatal(x, y)
	}
	if resolved := read("resolved"); resolved.Decision != "accept" || post(client, "accept") != 409 {
		t.Fatal(resolved)
	}
	if s.Status().State != "ready" {
		t.Fatal("unexpected duplicate RPC")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".amida", "run")
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	token := filepath.Join(dir, strconv.Itoa(int(client.Port))+"-test.token")
	if err = os.WriteFile(token, []byte(client.Token), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := &cobra.Command{SilenceUsage: true, SilenceErrors: true}
	cli.AddCommands(cmd, &client.Port)
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetArgs([]string{"approval", "list", "--instance", a.InstanceID.String()})
	if err = cmd.ExecuteContext(ctx); err != nil || !strings.Contains(buf.String(), req.ID) {
		t.Fatal(err, buf.String())
	}
	cmd.SetArgs([]string{"approval", "answer", req.ID, "accept", "--instance", a.InstanceID.String()})
	if err = cmd.ExecuteContext(ctx); err == nil || !strings.Contains(err.Error(), "409") {
		t.Fatal("CLI did not reject duplicate decision", err)
	}
	if err = turn.Complete(ctx); err != nil {
		t.Fatal(err)
	}
}
