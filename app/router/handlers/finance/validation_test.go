package finance

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Requests run at the same time, so the check for a validation error must not write to a shared variable.
// The race detector of make test fails this test when it does.
func TestInvalidRequestsAtTheSameTime(t *testing.T) {
	h, end := SampleHandler(t)
	defer end()

	tcs := []struct {
		name    string
		handler http.Handler
		body    string
		want    string
	}{
		{
			name:    "account provider",
			handler: h.CreateAccountProvider(),
			body:    `{"name":""}`,
			want:    "name cannot be empty\n",
		},
		{
			name:    "instrument",
			handler: h.CreateInstrument(),
			body:    `{"symbol":"","type":"stock","exchange":"SIX","currency":"CHF"}`,
			want:    "symbol cannot be empty\n",
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			var wg sync.WaitGroup
			for range 8 {
				wg.Go(func() {
					rec := httptest.NewRecorder()
					req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(tc.body))
					tc.handler.ServeHTTP(rec, req)
					if rec.Code != http.StatusBadRequest || rec.Body.String() != tc.want {
						t.Errorf("got %d %q, want %d %q", rec.Code, rec.Body, http.StatusBadRequest, tc.want)
					}
				})
			}
			wg.Wait()
		})
	}
}
