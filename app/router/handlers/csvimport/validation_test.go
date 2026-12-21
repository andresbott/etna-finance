package csvimport

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/andresbott/etna/internal/csvimport"
)

// Requests run at the same time, so the check for a validation error must not write to a shared variable.
// The race detector of make test fails this test when it does.
func TestInvalidProfilesAtTheSameTime(t *testing.T) {
	// the store refuses the empty name before it uses the database
	h := ProfileHandler{Store: &csvimport.Store{}}
	const want = "name cannot be empty\n"

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(`{"name":""}`))
			h.CreateProfile().ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest || rec.Body.String() != want {
				t.Errorf("got %d %q, want %d %q", rec.Code, rec.Body, http.StatusBadRequest, want)
			}
		})
	}
	wg.Wait()
}
