package api

import (
	"strings"
	"testing"
)

func TestInvalidApproval(t *testing.T) {
	for _, body := range []string{`{}`, `{"approved":null}`, `{"approved":"false"}`, `{"approved":true,"approved":false}`, `{"approved":false,"x":0}`, `{"approved":true}{}`} {
		if _, err := approval(strings.NewReader(body)); err == nil {
			t.Errorf("accepted %s", body)
		}
	}
}
