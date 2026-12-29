package render

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

// The text of an internal error tells about the database: only the logs get it.
func TestInternalErrorsStayInTheLogs(t *testing.T) {
	for _, message := range []string{"", "GetUser"} {
		rec := httptest.NewRecorder()
		Error(rec, httptest.NewRequest("GET", "/", nil), errors.New(`pq: relation "users" does not exist`), message)
		if rec.Code != 500 || strings.Contains(rec.Body.String(), "pq:") {
			t.Errorf("%q: %d %s", message, rec.Code, rec.Body)
		}
	}
}
