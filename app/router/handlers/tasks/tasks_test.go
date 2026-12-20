package tasks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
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

// scheduleHandler returns a handler with one schedule, of the backup task, in a database of its own.
func scheduleHandler(t *testing.T) (*Handler, *sql.DB) {
	t.Helper()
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
	if _, err := store.Create(t.Context(), taskrunner.Schedule{TaskName: tasks.BackupTaskName, CronExpression: "0 0 3 * * *", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	return &Handler{ScheduleStore: store}, sqlDB
}

// callTask calls the handler for a task, and returns the status and the body of the answer.
func callTask(t *testing.T, handler http.Handler, task, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/", strings.NewReader(body))
	req = mux.SetURLVars(req, map[string]string{"name": task})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if want := "application/json"; rec.Code == http.StatusOK && rec.Header().Get("Content-Type") != want {
		t.Errorf("got content type %q, want %q", rec.Header().Get("Content-Type"), want)
	}
	return rec.Code, strings.TrimSuffix(rec.Body.String(), "\n")
}

func TestScheduleChange(t *testing.T) {
	t.Parallel()
	const (
		backup, fxImport = tasks.BackupTaskName, tasks.FXImportTaskName

		unknown     = "unknown task: nope"
		noSchedule  = "schedule not found for task: " + fxImport
		invalidJSON = "invalid JSON: unexpected EOF"
		cronMissing = "cron_expression required"
		invalidCron = "invalid cron_expression: parse cron expression: invalid expression length"
		emptyCron   = "invalid cron_expression: cron expression is required"
	)
	upsert, patch, remove := (*Handler).UpsertTask, (*Handler).PatchTask, (*Handler).DeleteTaskSchedule
	cases := []struct {
		name       string
		handler    func(h *Handler) http.Handler
		task, body string
		wantStatus int
		wantBody   string // of an error
		wantCron   string // of the task, afterwards; empty means no schedule
		enabled    bool
	}{
		{"upsert replaces", upsert, backup, `{"cron_expression":"0 4 * * *","enabled":false}`, http.StatusOK, "", "0 0 4 * * *", false},
		{"upsert creates", upsert, fxImport, `{"cron_expression":"0 4 * * *","enabled":false}`, http.StatusOK, "", "0 0 4 * * *", false},
		{"upsert enables by default", upsert, fxImport, `{"cron_expression":"0 0 5 * * *"}`, http.StatusOK, "", "0 0 5 * * *", true},
		{"upsert of an unknown task", upsert, "nope", `{`, http.StatusNotFound, unknown, "", false},
		{"upsert without a task", upsert, "", `{`, http.StatusBadRequest, "task name required", "", false},
		{"upsert with broken JSON", upsert, backup, `{`, http.StatusBadRequest, invalidJSON, "0 0 3 * * *", true},
		{"upsert without a cron", upsert, backup, `{"enabled":false}`, http.StatusBadRequest, cronMissing, "0 0 3 * * *", true},
		{"upsert with a bad cron", upsert, backup, `{"cron_expression":"x"}`, http.StatusBadRequest, invalidCron, "0 0 3 * * *", true},

		{"patch of the cron", patch, backup, `{"cron_expression":"0 4 * * *"}`, http.StatusOK, "", "0 0 4 * * *", true},
		{"patch of enabled", patch, backup, `{"enabled":false}`, http.StatusOK, "", "0 0 3 * * *", false},
		{"patch of nothing", patch, backup, `{}`, http.StatusOK, "", "0 0 3 * * *", true},
		{"patch of an unknown task", patch, "nope", `{`, http.StatusNotFound, unknown, "", false},
		{"patch without a task", patch, "", `{`, http.StatusBadRequest, "task name required", "", false},
		{"patch without a schedule, before the body", patch, fxImport, `{`, http.StatusNotFound, noSchedule, "", false},
		{"patch with broken JSON", patch, backup, `{`, http.StatusBadRequest, invalidJSON, "0 0 3 * * *", true},
		{"patch with a bad cron", patch, backup, `{"cron_expression":"x","enabled":false}`, http.StatusBadRequest, invalidCron, "0 0 3 * * *", true},
		{"patch with an empty cron", patch, backup, `{"cron_expression":""}`, http.StatusBadRequest, emptyCron, "0 0 3 * * *", true},

		{"delete", remove, backup, "", http.StatusNoContent, "", "", false},
		{"delete of an unknown task", remove, "nope", "", http.StatusNotFound, unknown, "", false},
		{"delete without a task", remove, "", "", http.StatusBadRequest, "task name required", "", false},
		{"delete without a schedule", remove, fxImport, "", http.StatusNotFound, noSchedule, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, _ := scheduleHandler(t)
			status, body := callTask(t, tc.handler(h), tc.task, tc.body)
			if status != tc.wantStatus {
				t.Errorf("got status %d, want %d", status, tc.wantStatus)
			}

			sch, err := h.ScheduleStore.GetByTaskName(t.Context(), tc.task)
			if err != nil && !errors.Is(err, taskrunner.ErrScheduleNotFound) {
				t.Fatal(err)
			}
			if sch.CronExpression != tc.wantCron || sch.Enabled != tc.enabled {
				t.Errorf("got schedule %q, enabled %t, want %q, enabled %t", sch.CronExpression, sch.Enabled, tc.wantCron, tc.enabled)
			}
			if tc.wantStatus == http.StatusOK {
				checkTaskAnswer(t, body, tc.task, sch)
			} else if body != tc.wantBody {
				t.Errorf("got body %q, want %q", body, tc.wantBody)
			}
		})
	}
}

// checkTaskAnswer checks that the body has the full definition of the task and the stored schedule.
func checkTaskAnswer(t *testing.T, body, task string, schedule taskrunner.Schedule) {
	t.Helper()
	var got TaskWithSchedule
	if err := json.Unmarshal([]byte(body), &got); err != nil || got.Schedule == nil {
		t.Fatalf("got body %q, error %v, want a task with a schedule", body, err)
	}
	// A new schedule that is off is stored in two steps, and the answer has the time of the first one.
	if !schedule.Enabled && got.Schedule.UpdatedAt.Equal(schedule.CreatedAt) {
		schedule.UpdatedAt = schedule.CreatedAt
	}
	i := slices.IndexFunc(tasks.AvailableTasks, func(def tasks.TaskDef) bool { return def.ID == task })
	want, err := json.Marshal(TaskWithSchedule{TaskDef: tasks.AvailableTasks[i], Schedule: &schedule})
	if err != nil {
		t.Fatal(err)
	}
	if body != string(want) {
		t.Errorf("got body  %s\nwant body %s", body, want)
	}
}

func TestGetTask(t *testing.T) {
	t.Parallel()
	h, _ := scheduleHandler(t)
	status, body := callTask(t, h.GetTask(), tasks.BackupTaskName, "")
	sch, err := h.ScheduleStore.GetByTaskName(t.Context(), tasks.BackupTaskName)
	if err != nil {
		t.Fatal(err)
	}
	if status != http.StatusOK {
		t.Errorf("got status %d, want 200", status)
	}
	checkTaskAnswer(t, body, tasks.BackupTaskName, sch)

	for _, tc := range []struct {
		task       string
		wantStatus int
		wantBody   string
	}{
		{"", http.StatusBadRequest, "task name required"},
		{"nope", http.StatusNotFound, "unknown task: nope"},
		{tasks.DebugFailTaskName, http.StatusOK, `{"id":"` + tasks.DebugFailTaskDef.ID + `","name":"` + tasks.DebugFailTaskDef.Name + `","description":"` + tasks.DebugFailTaskDef.Description + `"}`},
	} {
		if status, body := callTask(t, h.GetTask(), tc.task, ""); status != tc.wantStatus || body != tc.wantBody {
			t.Errorf("task %q: got %d %s, want %d %s", tc.task, status, body, tc.wantStatus, tc.wantBody)
		}
	}
}

// The task exists in both modes, or only outside of production.
func TestScheduleChange_Production(t *testing.T) {
	t.Parallel()
	h, _ := scheduleHandler(t)
	for _, production := range []bool{false, true} {
		h.ProductionMode = production
		for task, want := range map[string]int{tasks.BackupTaskName: http.StatusOK, tasks.LogOnlyTaskName: http.StatusOK} {
			if production && task == tasks.LogOnlyTaskName {
				want = http.StatusNotFound
			}
			if status, body := callTask(t, h.UpsertTask(), task, `{"cron_expression":"0 4 * * *"}`); status != want {
				t.Errorf("production %t, task %s: got %d %s, want %d", production, task, status, body, want)
			}
		}
	}
}

func TestScheduleChange_Unavailable(t *testing.T) {
	t.Parallel()
	broken, db := scheduleHandler(t)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	const body = `{"cron_expression":"0 4 * * *"}`
	for name, handler := range map[string]func(h *Handler) http.Handler{
		"upsert": (*Handler).UpsertTask, "patch": (*Handler).PatchTask, "delete": (*Handler).DeleteTaskSchedule,
	} {
		// the store is checked before the name of the task
		if status, got := callTask(t, handler(&Handler{}), "nope", body); status != http.StatusServiceUnavailable || got != "schedules not available" {
			t.Errorf("%s without a store: got %d %q", name, status, got)
		}
		if status, got := callTask(t, handler(broken), tasks.BackupTaskName, body); status != http.StatusInternalServerError || got != "sql: database is closed" {
			t.Errorf("%s with a closed database: got %d %q", name, status, got)
		}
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
