package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/go-bumbu/http/middleware"
	"github.com/gorilla/mux"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/andresbott/etna/app/tasks"
	"github.com/andresbott/etna/internal/taskrunner"
)

// A client that disconnects right after its change is stored must not leave the scheduler without jobs: the refresh
// clears all of them before it reads the schedules again.
func TestScheduleChange_ClientDisconnects(t *testing.T) {
	t.Parallel()
	const everySecond = "* * * * * *"
	cases := []struct {
		name    string
		method  string
		body    string
		handler func(h *Handler) http.Handler
	}{
		{"upsert", http.MethodPut, `{"cron_expression":"0 0 3 * * *"}`, (*Handler).UpsertTask},
		{"patch", http.MethodPatch, `{"enabled":false}`, (*Handler).PatchTask},
		{"delete", http.MethodDelete, "", (*Handler).DeleteTaskSchedule},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// A file as in a running etna: a cancelled context can drop the connection of an in-memory database
			db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "etna.db")), &gorm.Config{Logger: logger.Discard})
			if err != nil {
				t.Fatal(err)
			}
			sqlDB, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = sqlDB.Close() })
			store, err := taskrunner.NewScheduleStore(db)
			if err != nil {
				t.Fatal(err)
			}
			fired := make(chan string, 1)
			scheduler, err := taskrunner.NewScheduler(taskrunner.SchedulerCfg{
				ScheduleStore: store,
				Enqueuer: taskrunner.FuncEnqueuer(func(_ context.Context, name string) error {
					select {
					case fired <- name:
					default:
					}
					return nil
				}),
				Logger: slog.New(slog.DiscardHandler),
			})
			if err != nil {
				t.Fatal(err)
			}
			// Started without schedules, so only the refresh of the handler can load the jobs.
			scheduler.Start(t.Context())
			t.Cleanup(scheduler.Stop)
			for _, name := range []string{tasks.BackupTaskName, tasks.FXImportTaskName} {
				if _, err := store.Create(t.Context(), taskrunner.Schedule{TaskName: name, CronExpression: everySecond, Enabled: true}); err != nil {
					t.Fatal(err)
				}
			}

			ctx, disconnect := context.WithCancel(t.Context())
			defer disconnect()
			const committed = "gorm:commit_or_rollback_transaction"
			stop := func(*gorm.DB) { disconnect() }
			if err := errors.Join(
				db.Callback().Update().After(committed).Register("test:disconnect", stop),
				db.Callback().Delete().After(committed).Register("test:disconnect", stop),
			); err != nil {
				t.Fatal(err)
			}

			h := &Handler{ScheduleStore: store, Scheduler: scheduler}
			req := httptest.NewRequestWithContext(ctx, tc.method, "/", strings.NewReader(tc.body))
			req = mux.SetURLVars(req, map[string]string{"name": tasks.BackupTaskName})
			tc.handler(h).ServeHTTP(httptest.NewRecorder(), req)
			if ctx.Err() == nil {
				t.Fatal("the change was not stored, so the client did not disconnect")
			}

			select {
			case name := <-fired:
				if name != tasks.FXImportTaskName {
					t.Errorf("the scheduler ran %q, want only %q", name, tasks.FXImportTaskName)
				}
			case <-time.After(5 * time.Second):
				t.Error("the scheduler lost the job of the other task")
			}
		})
	}
}

// TestTriggerTask_ResponseNotWrappedByMiddleware verifies that the trigger endpoint's
// 202 Accepted success response survives the production middleware with its body intact.
//
// The app wires middleware.New(Cfg{JsonErrors: true}) (see app/router/main.go). Older
// versions of go-bumbu/http wrapped the body of ANY non-200 response into
// {"error": <body>, "code": <status>}, which buried execution_id for clients that read it
// (e.g. the backup page). go-bumbu/http v0.5.0+ only wraps genuine error responses
// (status < 200 || >= 400), so a 202 is forwarded unchanged. This test guards that.
func TestTriggerTask_ResponseNotWrappedByMiddleware(t *testing.T) {
	runner, err := taskrunner.NewRunner(taskrunner.Cfg{})
	if err != nil {
		t.Fatalf("new runner: %v", err)
	}
	// Register a no-op under the "backup" task id so AddRun succeeds. We do not start
	// the runner; we only need the trigger to enqueue and return an execution id.
	runner.RegisterTask(func(_ context.Context) error { return nil }, "backup", 0)

	h := &Handler{Runner: runner}

	// Wrap with the production middleware (JsonErrors: true), as in app/router/main.go.
	mid := middleware.New(middleware.Cfg{JsonErrors: true, Logger: slog.New(slog.DiscardHandler)})
	handler := mid.Middleware(h.TriggerTask())

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/tasks/backup/trigger", nil)
	req = mux.SetURLVars(req, map[string]string{"name": "backup"})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", rec.Code)
	}

	var body struct {
		ExecutionID string `json:"execution_id"`
		Error       string `json:"error"`
		Code        int    `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body %q: %v", rec.Body.String(), err)
	}
	if body.Error != "" || body.Code != 0 {
		t.Fatalf("response was wrapped by the middleware into an error envelope: %q", rec.Body.String())
	}
	if body.ExecutionID == "" {
		t.Fatalf("execution_id missing/empty in response: %q", rec.Body.String())
	}
}
