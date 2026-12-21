package backup

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/text/currency"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/toolsdata"
)

// The account IDs in the params of a tax entry follow the accounts, which get new IDs in a restore.
func TestRestoreRemapsTaxEntryAccounts(t *testing.T) {
	ctx := t.Context()
	src := newScheduleTestStores(t, "file:taxRemapSrc?mode=memory&cache=shared")
	providerID, err := src.accounting.CreateAccountProvider(ctx, accounting.AccountProvider{Name: "Bank"})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]uint{}
	for _, name := range []string{"gone 1", "gone 2", "Savings"} {
		id, err := src.accounting.CreateAccount(ctx, accounting.Account{
			AccountProviderID: providerID, Name: name, Currency: currency.CHF, Type: accounting.SavingsAccountType,
		})
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = id
	}
	// Two deleted accounts leave a gap, so the restore gives Savings a lower ID
	for _, name := range []string{"gone 1", "gone 2"} {
		if err := src.accounting.DeleteAccount(ctx, ids[name]); err != nil {
			t.Fatal(err)
		}
	}
	taxParams := `{"kind":"wealth","accountIds":[` + uintText(ids["Savings"]) + `,` + uintText(ids["gone 1"]) +
		`],"allowance":50000,"rateMode":"fixed","fixedRatePct":0.3}`
	otherParams := `{"accountIds":[` + uintText(ids["Savings"]) + `]}`
	for _, cs := range []toolsdata.CaseStudy{
		{ToolType: taxSimulatorToolType, Name: "Wealth tax", Params: json.RawMessage(taxParams)},
		{ToolType: "portfolio-simulator", Name: "Other tool", Params: json.RawMessage(otherParams)},
	} {
		if _, err := src.toolsdata.Create(ctx, cs); err != nil {
			t.Fatal(err)
		}
	}

	zipFile := filepath.Join(t.TempDir(), "backup.zip")
	if err := ExportToFile(ctx, src.stores(), zipFile); err != nil {
		t.Fatal(err)
	}
	dst := newScheduleTestStores(t, "file:taxRemapDst?mode=memory&cache=shared")
	if err := Import(ctx, dst.stores(), zipFile, nil); err != nil {
		t.Fatal(err)
	}

	savingsID := accountIDByName(ctx, t, dst.accounting, "Savings")
	if savingsID == ids["Savings"] {
		t.Fatalf("the restore kept the ID %d of Savings, so the test proves nothing", savingsID)
	}
	studies, err := dst.toolsdata.ListAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]map[string]any{}
	for _, cs := range studies {
		var params map[string]any
		if err := json.Unmarshal(cs.Params, &params); err != nil {
			t.Fatal(err)
		}
		got[cs.Name] = params
	}
	want := map[string]map[string]any{
		"Wealth tax": {
			"kind": "wealth", "accountIds": []any{float64(savingsID)}, "allowance": float64(50000),
			"rateMode": "fixed", "fixedRatePct": 0.3,
		},
		// Other tools keep their params as they were
		"Other tool": {"accountIds": []any{float64(ids["Savings"])}},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("unexpected params after the restore (-want +got):\n%s", diff)
	}
}

func TestRemapTaxAccountIDsKeepsUnreadableParams(t *testing.T) {
	for _, params := range []string{`not json`, `{"kind":"income"}`, `{"accountIds":"bad"}`} {
		got := remapTaxAccountIDs(json.RawMessage(params), map[uint]uint{1: 2})
		if string(got) != params {
			t.Errorf("remapTaxAccountIDs(%s) = %s, want it unchanged", params, got)
		}
	}
}

func uintText(v uint) string {
	out, _ := json.Marshal(v)
	return string(out)
}

func accountIDByName(ctx context.Context, t *testing.T, store *accounting.Store, name string) uint {
	t.Helper()
	accounts, err := store.ListAccounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range accounts {
		if a.Name == name {
			return a.ID
		}
	}
	t.Fatalf("no account %q after the restore", name)
	return 0
}
