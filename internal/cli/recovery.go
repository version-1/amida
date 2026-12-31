package cli

import (
	"io"

	"github.com/version-1/amida/internal/api"
)

func (s *session) recovery(run, attempt, choice string) error {
	if !identifier.MatchString(run) || !identifier.MatchString(attempt) {
		return errInvalid
	}
	switch choice {
	case "", "retry", "fail", "cancel":
	default:
		return errInvalid
	}
	if err := s.verify(); err != nil {
		return err
	}
	path := "runs/" + run + "/recovery/" + attempt
	if choice != "" {
		return s.display("POST", path, api.DecideRecoveryJSONBody{Decision: api.DecideRecoveryJSONBodyDecision(choice)}, &api.Recovery{})
	}
	if err := s.display("GET", path, nil, &api.Recovery{}); err != nil {
		return err
	}
	res, err := s.open(s.ctx, "GET", "runs/"+run+"/history/attempts/"+attempt+"/log", nil, "")
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	_, err = io.Copy(s.out, res.Body)
	return err
}
