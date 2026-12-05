package httpx

import (
	"errors"
	"net/http"
	"testing"
)

func TestBadRequestFrom(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"concurrency must be 1 to 4", "Concurrency must be 1 to 4."},
		{"Already upper", "Already upper."},
		{"", "."},
	} {
		e := BadRequestFrom(errors.New(tc.in))
		if e.Status != http.StatusBadRequest || e.Code != "invalid_request" || e.Message != tc.want {
			t.Errorf("BadRequestFrom(%q) = %d %s %q, want 400 invalid_request %q", tc.in, e.Status, e.Code, e.Message, tc.want)
		}
	}
}
