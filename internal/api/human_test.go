package api

import (
	"strings"
	"testing"
)

func TestInvalidApproval(t *testing.T) {
	for _, body := range []string{`{}`, `{"value":null}`, `{"value":true}`, `{"value":42}`, `{"Value":"x"}`, `{"value":"x","approved":false}`, `{"value":"x","value":"y"}`, `{"approved":null}`, `{"approved":"false"}`, `{"approved":true,"approved":false}`, `{"approved":false,"x":0}`, `{"approved":true}{}`} {
		if _, err := humanResponse(strings.NewReader(body)); err == nil {
			t.Errorf("accepted %s", body)
		}
	}
}
