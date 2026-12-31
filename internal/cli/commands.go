package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/spf13/cobra"
	"github.com/version-1/amida/internal/api"
)

var (
	errInvalid     = errors.New("invalid command arguments")
	errBadResponse = errors.New("invalid daemon response")
	errUnavailable = errors.New("daemon connection failed")
	identifier     = regexp.MustCompile("^[a-zA-Z0-9_-]+$")
)

func localClient(port uint16) (Client, error) {
	home, err := os.UserHomeDir()
	if err != nil || port == 0 {
		return Client{}, errInvalid
	}
	files, err := filepath.Glob(filepath.Join(home, ".amida", "run", fmt.Sprintf("%d-*.token", port)))
	if err != nil || len(files) != 1 {
		return Client{}, errors.New("expected one daemon credential for this port")
	}
	token, err := os.ReadFile(files[0])
	if err != nil || len(token) == 0 {
		return Client{}, errors.New("cannot read daemon credential")
	}
	return Client{Port: port, Token: string(token)}, nil
}

// AddCommands leaves the root command responsible for serving the daemon.
func AddCommands(root *cobra.Command, port *uint16) {
	project := &cobra.Command{Use: "project", Short: "Manage registered projects"}
	workflow := &cobra.Command{Use: "workflow", Short: "List saved workflows"}
	run := &cobra.Command{Use: "run", Short: "Start and monitor runs"}
	artifact := &cobra.Command{Use: "artifact", Short: "List and download artifacts"}
	approval := &cobra.Command{Use: "approval", Short: "Inspect and answer Codex approvals"}
	root.AddCommand(project, workflow, run, artifact, approval)
	add := func(parent *cobra.Command, use, help string, scoped bool, action func(*session, []string) error) *cobra.Command {
		var instance string
		cmd := &cobra.Command{Use: use, Short: help, Args: cobra.ExactArgs(len(strings.Fields(use)) - 1), RunE: func(cmd *cobra.Command, args []string) error {
			c, err := localClient(*port)
			if err != nil {
				return err
			}
			s := &session{Client: c, ctx: cmd.Context(), out: cmd.OutOrStdout()}
			if scoped {
				id, err := uuid.Parse(instance)
				if err != nil || id == uuid.Nil {
					return errors.New("specify --instance with the registered instance UUID")
				}
				s.project = "projects/" + id.String()
			}
			return action(s, args)
		}}
		cmd.SetFlagErrorFunc(func(*cobra.Command, error) error { return errInvalid })
		if scoped {
			cmd.Flags().StringVar(&instance, "instance", "", "registered instance UUID (required)")
		}
		parent.AddCommand(cmd)
		return cmd
	}
	add(run, "recovery RUN ATTEMPT", "Show recovery evidence and masked logs", true, func(s *session, a []string) error {
		return s.recovery(a[0], a[1], "")
	})
	add(run, "recover RUN ATTEMPT DECISION", "Choose retry, fail or cancel", true, func(s *session, a []string) error {
		if a[2] == "" {
			return errInvalid
		}
		return s.recovery(a[0], a[1], a[2])
	})
	add(approval, "list", "Show approval requests and available decisions", true, func(s *session, _ []string) error {
		if err := s.verify(); err != nil {
			return err
		}
		return s.display("GET", "approvals", nil, &[]api.ApprovalRecord{})
	})
	add(approval, "answer ID DECISION", "Record a decision for a pending request", true, func(s *session, a []string) error {
		id, err := uuid.Parse(a[0])
		if err != nil || a[1] == "" {
			return errInvalid
		}
		if err = s.verify(); err != nil {
			return err
		}
		return s.display("POST", "approvals/"+id.String(), api.AnswerApprovalJSONBody{Decision: a[1]}, &map[string]string{})
	})
	add(project, "register DIR", "Register an existing project on a management daemon", false, func(s *session, a []string) error {
		path, err := filepath.Abs(a[0])
		if err != nil {
			return errInvalid
		}
		return s.display("POST", "projects/register", api.Directory{Path: path}, &api.Profile{})
	})
	add(project, "list", "List projects on a management daemon", false, func(s *session, _ []string) error {
		return s.display("GET", "projects", nil, &[]api.Profile{})
	})
	add(project, "show", "Reopen the selected project and show its trust state", true, func(s *session, _ []string) error {
		return s.display("POST", s.project+"/reopen", nil, &api.Profile{})
	})
	add(project, "trust", "Allow execution in the selected instance", true, func(s *session, _ []string) error {
		return s.display("PUT", s.project+"/trust", api.Trust{Trusted: true}, &api.Profile{})
	})
	add(workflow, "list", "List workflow IDs and versions", true, func(s *session, _ []string) error {
		if err := s.verify(); err != nil {
			return err
		}
		return s.display("GET", "workflows", nil, &[]api.Workflow{})
	})
	var input string
	start := add(run, "start WORKFLOW VERSION", "Start without waiting for completion", true, func(s *session, a []string) error {
		v, err := strconv.Atoi(a[1])
		var obj map[string]any
		if err != nil || v < 1 || !identifier.MatchString(a[0]) || json.Unmarshal([]byte(input), &obj) != nil || obj == nil {
			return errInvalid
		}
		if err = s.verify(); err != nil {
			return err
		}
		return s.display("POST", "workflows/"+a[0]+"/runs", api.StartRunJSONBody{Version: v, Input: &obj}, &api.Run{})
	})
	start.Flags().StringVar(&input, "input", "{}", "workflow input as a JSON object")
	for op, help := range map[string]string{"status": "Show run status", "follow": "Follow events until completion", "cancel": "Cancel a run"} {
		add(run, op+" RUN", help, true, func(s *session, a []string) error {
			if !identifier.MatchString(a[0]) {
				return errInvalid
			}
			if err := s.verify(); err != nil {
				return err
			}
			path := "runs/" + a[0]
			if op == "follow" {
				return s.follow(a[0])
			}
			if op == "cancel" {
				return s.display("POST", path+"/cancel", nil, &api.Run{})
			}
			var r api.Run
			if err := s.display("GET", path, nil, &r); err != nil {
				return err
			}
			return outcome(r.Status)
		})
	}
	human := &cobra.Command{Use: "human", Short: "List and respond to Human requests"}
	root.AddCommand(human)
	add(human, "list RUN", "List pending Human requests", true, func(s *session, args []string) error {
		return s.human(args, nil)
	})
	add(human, "answer RUN REQUEST TEXT", "Submit a required text answer", true, func(s *session, args []string) error {
		return s.human(args, api.HumanValue{Value: args[2]})
	})
	for _, verb := range []string{"approve", "reject"} {
		add(human, verb+" RUN REQUEST", "Respond to an approval request", true, func(s *session, args []string) error {
			return s.human(args, api.HumanDecision{Approved: verb == "approve"})
		})
	}
	add(artifact, "list", "List artifact IDs and their run IDs", true, func(s *session, _ []string) error {
		if err := s.verify(); err != nil {
			return err
		}
		return s.display("GET", "artifacts", nil, &[]api.Artifact{})
	})
	add(artifact, "get ID", "Write artifact bytes to stdout", true, func(s *session, a []string) error {
		id, err := uuid.Parse(a[0])
		if err != nil {
			return errInvalid
		}
		if err = s.verify(); err != nil {
			return err
		}
		res, err := s.open(s.ctx, "GET", "artifacts/"+id.String()+"/content", nil, "")
		if err != nil {
			return err
		}
		defer func() { _ = res.Body.Close() }()
		if _, err = io.Copy(s.out, res.Body); err != nil {
			return errors.New("artifact transfer failed")
		}
		return nil
	})
}

type session struct {
	Client
	ctx     context.Context
	out     io.Writer
	project string
}

// The daemon scopes unqualified routes by token. Check the user's selection
// against the same credential before touching a workflow, run or artifact.
func (s *session) verify() error {
	var p api.Profile
	if err := s.request("POST", s.project+"/reopen", nil, &p); err != nil {
		return err
	}
	if s.project != "projects/"+p.InstanceId.String() {
		return errBadResponse
	}
	return nil
}

type httpFailure int

func (h httpFailure) Error() string {
	return fmt.Sprintf("daemon: HTTP %d %s", h, http.StatusText(int(h)))
}

func (s *session) open(ctx context.Context, method, path string, body io.Reader, cursor string) (*http.Response, error) {
	res, err := s.send(ctx, method, "/api/v1/"+path, body, cursor)
	if err != nil {
		return nil, errUnavailable
	}
	if res.StatusCode/100 != 2 {
		_ = res.Body.Close()
		return nil, httpFailure(res.StatusCode)
	}
	return res, nil
}

func (s *session) request(method, path string, input, dst any) error {
	ctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
	defer cancel()
	var body io.Reader
	if input != nil {
		b, err := json.Marshal(input)
		if err != nil {
			return errInvalid
		}
		body = bytes.NewReader(b)
	}
	res, err := s.open(ctx, method, path, body, "")
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if dst == nil {
		if res.StatusCode != http.StatusNoContent {
			return errBadResponse
		}
		return nil
	}
	if json.NewDecoder(res.Body).Decode(dst) != nil {
		return errBadResponse
	}
	return nil
}

func (s *session) display(method, path string, input, dst any) error {
	if err := s.request(method, path, input, dst); err != nil {
		return err
	}
	return s.write(dst)
}
func (s *session) write(v any) error {
	if json.NewEncoder(s.out).Encode(v) != nil {
		return errors.New("cannot write output")
	}
	return nil
}
