package cli

import (
	"github.com/google/uuid"
	"github.com/version-1/amida/internal/api"
)

func (s *session) human(args []string, approved bool) error {
	run, err := uuid.Parse(args[0])
	if err != nil {
		return errInvalid
	}
	if err = s.verify(); err != nil {
		return err
	}
	path := "runs/" + run.String() + "/approvals"
	if len(args) == 1 {
		return s.display("GET", path, nil, &[]api.HumanRequest{})
	}
	request, err := uuid.Parse(args[1])
	if err != nil {
		return errInvalid
	}
	return s.request("POST", path+"/"+request.String(), api.RespondHumanJSONBody{Approved: approved}, nil)
}
