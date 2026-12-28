package csvimport

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/csvimport"
)

// The categories of rulesHandler. importHandler creates the first two.
const (
	catRefunds        uint = 1
	catFood           uint = 2
	catTransport      uint = 3
	catSnacks         uint = 4 // below Food
	catFoodOther      uint = 5 // below Snacks
	catTransportOther uint = 6 // below Transport
)

// rulesHandler returns a handler with patterns that collide for "GROCERY MARKET", and for "KIOSK TICKET" in two nested
// categories with the same name.
func rulesHandler(t *testing.T) *ImportHandler {
	t.Helper()
	h := importHandler(t)
	ctx := t.Context()
	for id, data := range map[uint]accounting.CategoryData{
		catRefunds: {Name: "Refunds", Type: accounting.IncomeCategory},
		catFood:    {Name: "Food", Type: accounting.ExpenseCategory},
	} {
		if err := h.FinStore.UpdateCategory(ctx, id, data); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		id, parent uint
		name       string
	}{
		{catTransport, 0, "Transport"},
		{catSnacks, catFood, "Snacks"},
		{catFoodOther, catSnacks, "Other"},
		{catTransportOther, catTransport, "Other"},
	} {
		id, err := h.FinStore.CreateCategory(ctx, accounting.CategoryData{Name: c.name, Type: accounting.ExpenseCategory}, c.parent)
		if err != nil || id != c.id {
			t.Fatalf("got category %d (error %v), want %d", id, err, c.id)
		}
	}
	for id, pattern := range map[uint]string{
		catFood: "GROCERY", catTransport: "GROCERY MARKET", catFoodOther: "KIOSK", catTransportOther: "TICKET",
	} {
		if err := h.CsvStore.SetCategoryPatterns(ctx, id, []csvimport.CategoryPattern{{Pattern: pattern}}); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

func addTx(t *testing.T, h *ImportHandler, tx accounting.Transaction) {
	t.Helper()
	if _, err := h.FinStore.CreateTransaction(t.Context(), tx); err != nil {
		t.Fatal(err)
	}
}

// previewRules returns one line per row of the preview.
func previewRules(t *testing.T, h *ImportHandler, body string) []string {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))
	w := httptest.NewRecorder()
	h.CategoryRulesPreview().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("got status %d: %s", w.Code, w.Body.String())
	}
	var rows []ReapplyRow
	if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	lines := make([]string, 0, len(rows))
	for _, r := range rows {
		lines = append(lines, fmt.Sprintf("%s %s: %q -> %d %q, changed %t, conflict %q",
			r.TransactionType, r.Description, r.CurrentCategoryName, r.NewCategoryID, r.NewCategoryName, r.Changed, r.Conflict))
	}
	return lines
}

func TestCategoryRulesPreview_Conflicts(t *testing.T) {
	h := rulesHandler(t)
	day := func(d int) time.Time { return time.Date(2025, 1, d, 0, 0, 0, 0, time.UTC) }
	addTx(t, h, accounting.Expense{Description: "GROCERY MARKET", Amount: 1, AccountID: 1, Date: day(1)})
	addTx(t, h, accounting.Expense{Description: "GROCERY MARKET", Amount: 1, AccountID: 1, CategoryID: catFood, Date: day(2)})
	addTx(t, h, accounting.Expense{Description: "GROCERY STORE", Amount: 1, AccountID: 1, Date: day(3)})
	addTx(t, h, accounting.Expense{Description: "GROCERY MARKET", Amount: 1, AccountID: 1, CategoryID: catTransport, Date: day(4)})
	addTx(t, h, accounting.Expense{Description: "GROCERY SHOP", Amount: 1, AccountID: 1, Date: day(5)})
	addTx(t, h, accounting.Income{Description: "GROCERY STORE", Amount: 1, AccountID: 1, Date: day(6)})

	const conflict = `-> 0 "", changed false, conflict "Matches Food (GROCERY) and Transport (GROCERY MARKET)"`
	want := []string{ // the newest first, and the conflicts before the rest
		`expense GROCERY MARKET: "Transport" ` + conflict,
		`expense GROCERY MARKET: "Food" ` + conflict,
		`expense GROCERY MARKET: "" ` + conflict,
		`expense GROCERY SHOP: "" -> 2 "Food", changed true, conflict ""`,
		`expense GROCERY STORE: "" -> 2 "Food", changed true, conflict ""`,
	}
	if diff := cmp.Diff(want, previewRules(t, h, "")); diff != "" {
		t.Errorf("unexpected rows (-want +got):\n%s", diff)
	}
}

func TestCategoryRulesPreview_NestedCategory(t *testing.T) {
	h := rulesHandler(t)
	date := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	addTx(t, h, accounting.Expense{Description: "KIOSK", Amount: 1, AccountID: 1, Date: date})
	addTx(t, h, accounting.Expense{Description: "KIOSK TICKET", Amount: 1, AccountID: 1, Date: date})
	addTx(t, h, accounting.Expense{Description: "KIOSK", Amount: 1, AccountID: 1, CategoryID: catTransportOther, Date: date.AddDate(0, 0, -1)})

	want := []string{ // only the path tells the two categories apart
		`expense KIOSK TICKET: "" -> 0 "", changed false, conflict "Matches Transport / Other (TICKET) and Food / Snacks / Other (KIOSK)"`,
		`expense KIOSK: "" -> 5 "Food / Snacks / Other", changed true, conflict ""`,
		`expense KIOSK: "Transport / Other" -> 5 "Food / Snacks / Other", changed true, conflict ""`,
	}
	if diff := cmp.Diff(want, previewRules(t, h, "")); diff != "" {
		t.Errorf("unexpected rows (-want +got):\n%s", diff)
	}
}

func TestCategoryRulesPreview_AdhocType(t *testing.T) {
	h := rulesHandler(t)
	date := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	addTx(t, h, accounting.Income{Description: "GROCERY MARKET", Amount: 1, AccountID: 1, Date: date})
	addTx(t, h, accounting.Expense{Description: "GROCERY MARKET", Amount: 1, AccountID: 1, Date: date})

	// The ad-hoc rule stands alone, so the stored patterns cause no conflict.
	got := previewRules(t, h, `{"adhocRule":{"categoryId":3,"pattern":"market"}}`)
	want := []string{`expense GROCERY MARKET: "" -> 3 "Transport", changed true, conflict ""`}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("unexpected rows (-want +got):\n%s", diff)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(`{"adhocRule":{"categoryId":99,"pattern":"market"}}`))
	checkAnswer(t, h.CategoryRulesPreview(), req, http.StatusBadRequest, "adhocRule.categoryId does not exist")
}

func TestParseCSV_Conflict(t *testing.T) {
	const csv = "Date;Text;Amount\n01.02.2025;GROCERY MARKET;-12.5\n"
	want := `{"rows":[{"rowNumber":2,"date":"2025-02-01","description":"GROCERY MARKET","amount":-12.5,"type":"expense","categoryId":0,` +
		`"categoryConflict":"Matches Food (GROCERY) and Transport (GROCERY MARKET)","isDuplicate":false}]}`
	checkAnswer(t, rulesHandler(t).ParseCSV(), parseRequest(t, "1", csv), http.StatusOK, want)
}

func TestCategoryRulesPreview_OneCategory(t *testing.T) {
	h := rulesHandler(t)
	if err := h.CsvStore.SetCategoryPatterns(t.Context(), catTransport, []csvimport.CategoryPattern{{Pattern: "GROCERY MARKET"}, {Pattern: "BUS"}}); err != nil {
		t.Fatal(err)
	}
	date := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, description := range []string{"GROCERY MARKET", "GROCERY STORE", "BUS"} {
		addTx(t, h, accounting.Expense{Description: description, Amount: 1, AccountID: 1, Date: date})
	}

	// The patterns of the other categories still count, so a conflict stays a conflict.
	got := previewRules(t, h, `{"categoryId":3}`)
	want := []string{
		`expense GROCERY MARKET: "" -> 0 "", changed false, conflict "Matches Food (GROCERY) and Transport (GROCERY MARKET)"`,
		`expense BUS: "" -> 3 "Transport", changed true, conflict ""`,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("unexpected rows (-want +got):\n%s", diff)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(`{"categoryId":99}`))
	checkAnswer(t, h.CategoryRulesPreview(), req, http.StatusBadRequest, "categoryId does not exist")
}
