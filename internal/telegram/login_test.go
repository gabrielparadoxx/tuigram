package telegram

import (
	"errors"
	"fmt"
	"testing"

	"github.com/gotd/td/tgerr"
)

func TestAPIProblems(t *testing.T) {
	for code, want := range map[string]error{"API_ID_INVALID": errBadAPI, "API_ID_PUBLISHED_FLOOD": errSharedAPI, "PHONE_NUMBER_INVALID": nil} {
		if got := apiProblem(fmt.Errorf("sending: %w", tgerr.New(400, code))); !errors.Is(got, want) {
			t.Errorf("%s: %v", code, got)
		}
	}
}
