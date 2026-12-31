package api

import (
	"strings"
	"testing"
)

func TestInvalidHumanResponse(t *testing.T) {
	for _, body := range []string{
		`{"value":"\ud800"}`, `{"value":"\udc00"}`, `{"value":"\ud800x"}`,
		`{}`, `{"value":null}`, `{"value":true}`, `{"value":42}`, `{"Value":"x"}`,
		`{"value":"x","approved":false}`, `{"value":"x","value":"y"}`, `{"approved":null}`,
		`{"approved":"false"}`, `{"approved":true,"approved":false}`, `{"approved":false,"x":0}`, `{"approved":true}{}`,
	} {
		if _, err := humanResponse(strings.NewReader(body)); err == nil {
			t.Errorf("accepted %s", body)
		}
	}
}

func TestHumanResponseUnicode(t *testing.T) {
	for body, want := range map[string]string{
		`{"value":"\ud83c\udf4e"}`: "🍎",
		`{"value":"\\ud800"}`:      `\ud800`,
		`{"value":" � "}`:          " � ",
	} {
		r, err := humanResponse(strings.NewReader(body))
		if err != nil || r.Value == nil || *r.Value != want {
			t.Errorf("%s: %+v, %v", body, r, err)
		}
	}
}
