package finance

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/andresbott/etna/internal/accounting"
)

// statusRecorder keeps every status that a handler writes. The embedded recorder keeps only the first one.
type statusRecorder struct {
	*httptest.ResponseRecorder
	statuses []int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.statuses = append(r.statuses, status)
	r.ResponseRecorder.WriteHeader(status)
}

// The store returns no validation error for an update today, so the database returns it here.
func TestUpdateAnswersAValidationErrorOnce(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	store, err := accounting.NewStore(db, nil)
	if err != nil {
		t.Fatal(err)
	}
	refuse := func(tx *gorm.DB) { _ = tx.AddError(accounting.ValidationError("refused")) }
	if err := db.Callback().Update().Before("gorm:update").Register("test:refuse", refuse); err != nil {
		t.Fatal(err)
	}
	h := Handler{Store: store}

	for name, handler := range map[string]http.Handler{
		"account provider": h.UpdateAccountProvider(1),
		"account":          h.UpdateAccount(1),
	} {
		t.Run(name, func(t *testing.T) {
			rec := &statusRecorder{ResponseRecorder: httptest.NewRecorder()}
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/", strings.NewReader(`{"name":"new"}`))
			handler.ServeHTTP(rec, req)
			if want := []int{http.StatusBadRequest}; !slices.Equal(rec.statuses, want) {
				t.Errorf("got statuses %v, want %v", rec.statuses, want)
			}
			if got := rec.Body.String(); got != "refused\n" {
				t.Errorf("got body %q, want %q", got, "refused\n")
			}
		})
	}
}
