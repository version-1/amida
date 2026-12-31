package cli

import (
	"bufio"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/version-1/amida/internal/api"
)

func outcome(status string) error {
	switch status {
	case "failed":
		return errors.New("run failed")
	case "cancelled":
		return errors.New("run cancelled")
	case "succeeded", "ready", "running", "waiting":
		return nil
	default:
		return errBadResponse
	}
}

func (s *session) follow(id string) error {
	var cursor int
	var snapshot api.Run
	refresh := func() error {
		var next api.Run
		if err := s.request("GET", "runs/"+id, nil, &next); err != nil {
			return err
		}
		if next.RunId != id || next.EventPosition < cursor {
			return errBadResponse
		}
		snapshot = next
		return nil
	}
	if err := refresh(); err != nil {
		return err
	}
	cursor = snapshot.EventPosition
	if err := s.write(snapshot); err != nil {
		return err
	}
	for failures := 0; ; {
		// A disconnect can also interrupt the status read after a final event.
		if cursor > snapshot.EventPosition {
			if err := refresh(); err != nil {
				return err
			}
			if err := s.write(snapshot); err != nil {
				return err
			}
		}
		if cursor == snapshot.EventPosition {
			if err := outcome(snapshot.Status); err != nil || snapshot.Status == "succeeded" {
				return err
			}
		}
		before := cursor
		err := s.stream(id, &cursor, func() (bool, error) {
			if cursor >= snapshot.EventPosition {
				if err := refresh(); err != nil {
					return false, err
				}
			}
			return cursor == snapshot.EventPosition && (snapshot.Status == "succeeded" || outcome(snapshot.Status) != nil), nil
		})
		if err == nil {
			if err = s.write(snapshot); err != nil {
				return err
			}
			return outcome(snapshot.Status)
		}
		if err == httpFailure(409) {
			if err = refresh(); err != nil {
				return err
			}
			cursor = snapshot.EventPosition
			if err = s.write(snapshot); err != nil {
				return err
			}
		} else if err != errUnavailable {
			return err
		}
		if cursor > before {
			failures = 0
		} else {
			failures++
		}
		if failures >= 5 {
			return errors.New("event stream disconnected")
		}
		select {
		case <-s.ctx.Done():
			return s.ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func (s *session) stream(id string, cursor *int, check func() (bool, error)) error {
	res, err := s.open(s.ctx, "GET", "runs/"+id+"/events", nil, strconv.Itoa(*cursor))
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	scan := bufio.NewScanner(res.Body)
	scan.Buffer(nil, 4<<20)
	var seq, data string
	for scan.Scan() {
		line := scan.Text()
		switch {
		case strings.HasPrefix(line, "id:"):
			seq = strings.TrimSpace(line[3:])
		case strings.HasPrefix(line, "data:"):
			data = strings.TrimSpace(line[5:])
		case line == "" && data != "":
			var e api.RunEvent
			if json.Unmarshal([]byte(data), &e) != nil || e.RunId != id || strconv.Itoa(e.EventId) != seq || e.EventId < 1 || e.Type == "" {
				return errBadResponse
			}
			seq, data = "", ""
			if e.EventId <= *cursor {
				continue
			}
			if e.EventId != *cursor+1 {
				return errUnavailable
			}
			if err = s.write(e); err != nil {
				return err
			}
			*cursor = e.EventId
			done, err := check()
			if done || err != nil {
				return err
			}
		}
	}
	return errUnavailable
}
