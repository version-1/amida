package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/spf13/cobra"
	"github.com/version-1/amida/internal/api"
)

// NewHumanCommand uses the authenticated client for the selected instance.
func NewHumanCommand(client Client) *cobra.Command {
	root := &cobra.Command{Use: "human"}
	run := func(cmd *cobra.Command, args []string) error {
		runID, err := uuid.Parse(args[0])
		if err != nil {
			return fmt.Errorf("invalid run ID")
		}
		path := "/api/v1/runs/" + runID.String() + "/human-requests"
		method, status := http.MethodGet, http.StatusOK
		var body io.Reader
		if len(args) == 2 {
			id, err := uuid.Parse(args[1])
			if err != nil {
				return fmt.Errorf("invalid request ID")
			}
			method, status = http.MethodPost, http.StatusNoContent
			path += "/" + id.String()
			body = strings.NewReader(fmt.Sprintf(`{"approved":%t}`, cmd.Name() == "approve"))
		}
		resp, err := client.Do(cmd.Context(), method, path, body)
		if err != nil {
			return fmt.Errorf("human request failed")
		}
		defer resp.Body.Close()
		if resp.StatusCode != status {
			return fmt.Errorf("human request failed (HTTP %d)", resp.StatusCode)
		}
		if method == http.MethodGet {
			var list []api.HumanRequest
			if err = json.NewDecoder(resp.Body).Decode(&list); err != nil {
				return fmt.Errorf("invalid human request list")
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(list)
		}
		return nil
	}
	root.AddCommand(&cobra.Command{Use: "list RUN", Args: cobra.ExactArgs(1), RunE: run})
	for _, name := range []string{"approve", "reject"} {
		root.AddCommand(&cobra.Command{Use: name + " RUN REQUEST", Args: cobra.ExactArgs(2), RunE: run})
	}
	return root
}
