package backup

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/appsettings"
	"github.com/andresbott/etna/internal/csvimport"
	"github.com/andresbott/etna/internal/filestore"
	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/papertrading"
	"github.com/andresbott/etna/internal/taskrunner"
	"github.com/andresbott/etna/internal/toolsdata"
)

// scheduleTestStores bundles the stores needed for a backup round-trip including schedules.
type scheduleTestStores struct {
	db         *gorm.DB
	accounting *accounting.Store
	marketdata *marketdata.Store
	csvimport  *csvimport.Store
	filestore  *filestore.Store
	toolsdata  *toolsdata.Store
	schedules  *taskrunner.ScheduleStore
	paper      *papertrading.Store
	settings   *appsettings.Store
	fileDir    string // base directory of the file store
}

// stores returns the stores in the form that the export and the import take.
func (s scheduleTestStores) stores() Stores {
	return Stores{
		DB: s.db, Accounting: s.accounting, MarketData: s.marketdata, AccountingMarketData: testMarketData, CSVImport: s.csvimport,
		Files: s.filestore, ToolsData: s.toolsdata, Schedules: s.schedules,
		PaperTrading: s.paper, Settings: s.settings,
	}
}

func newScheduleTestStores(t *testing.T, dsn string) scheduleTestStores {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("unable to connect to sqlite: %v", err)
	}
	mdStore, err := marketdata.NewStore(db)
	if err != nil {
		t.Fatalf("unable to create marketdata store: %v", err)
	}
	store, err := accounting.NewStore(db, testMarketData(mdStore))
	if err != nil {
		t.Fatalf("unable to connect to finance: %v", err)
	}
	csvStore, err := csvimport.NewStore(db)
	if err != nil {
		t.Fatalf("unable to create csvimport store: %v", err)
	}
	tdStore, err := toolsdata.NewStore(db)
	if err != nil {
		t.Fatalf("unable to create toolsdata store: %v", err)
	}
	fileDir := filepath.Join(t.TempDir(), "attachments")
	fileStore, err := filestore.New(db, fileDir, 10*1024*1024)
	if err != nil {
		t.Fatalf("unable to create filestore: %v", err)
	}
	schStore, err := taskrunner.NewScheduleStore(db)
	if err != nil {
		t.Fatalf("unable to create schedule store: %v", err)
	}
	paperStore, err := papertrading.NewStore(db, paperMarket{}, "CHF")
	if err != nil {
		t.Fatalf("unable to create paper trading store: %v", err)
	}
	settings, err := appsettings.NewStore(db, noFeatureData{})
	if err != nil {
		t.Fatalf("unable to create settings store: %v", err)
	}
	if _, err := settings.Init(t.Context(), appsettings.Settings{DateFormat: "YYYY-MM-DD"}); err != nil {
		t.Fatalf("unable to store the initial settings: %v", err)
	}
	return scheduleTestStores{
		db:         db,
		accounting: store, marketdata: mdStore, csvimport: csvStore,
		filestore: fileStore, toolsdata: tdStore, schedules: schStore,
		paper: paperStore, settings: settings, fileDir: fileDir,
	}
}

// TestScheduleRoundTrip verifies that task schedules survive an export -> import cycle.
func TestScheduleRoundTrip(t *testing.T) {
	src := newScheduleTestStores(t, "file:schedSource?mode=memory&cache=shared")

	if _, err := src.schedules.Create(t.Context(), taskrunner.Schedule{
		TaskName: "backup", CronExpression: "0 3 * * *", Enabled: true,
	}); err != nil {
		t.Fatalf("create enabled schedule: %v", err)
	}
	if _, err := src.schedules.Create(t.Context(), taskrunner.Schedule{
		TaskName: "sync", CronExpression: "0 */6 * * *", Enabled: false,
	}); err != nil {
		t.Fatalf("create disabled schedule: %v", err)
	}

	target := filepath.Join(t.TempDir(), "sched.zip")
	if err := export(t.Context(), src.stores(), target); err != nil {
		t.Fatalf("export failed: %v", err)
	}

	dst := newScheduleTestStores(t, "file:schedDest?mode=memory&cache=shared")
	// pre-existing schedule that must be wiped before restore
	if _, err := dst.schedules.Create(t.Context(), taskrunner.Schedule{
		TaskName: "stale", CronExpression: "0 0 * * *", Enabled: true,
	}); err != nil {
		t.Fatalf("create stale schedule: %v", err)
	}

	if err := Import(t.Context(), dst.stores(), target, nil); err != nil {
		t.Fatalf("import failed: %v", err)
	}

	got, err := dst.schedules.List(t.Context())
	if err != nil {
		t.Fatalf("list schedules: %v", err)
	}

	want := []taskrunner.Schedule{
		{TaskName: "backup", CronExpression: "0 3 * * *", Enabled: true},
		{TaskName: "sync", CronExpression: "0 */6 * * *", Enabled: false},
	}
	if diff := cmp.Diff(want, got,
		cmpopts.IgnoreFields(taskrunner.Schedule{}, "ID", "CreatedAt", "UpdatedAt"),
		cmpopts.SortSlices(func(a, b taskrunner.Schedule) bool { return a.TaskName < b.TaskName }),
	); diff != "" {
		t.Errorf("unexpected schedules after restore (-want +got):\n%s", diff)
	}
}
