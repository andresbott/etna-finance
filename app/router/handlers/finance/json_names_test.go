package finance

import (
	"reflect"
	"slices"
	"testing"
)

// The web UI reads and writes these names, so a rename of a Go field must not change them.
func TestJSONNames(t *testing.T) {
	tests := []struct {
		payload any
		want    []string // the names with an id, the ones that a Go rename is most likely to touch
	}{
		{payload: accountProviderPayload{}, want: []string{"id"}},
		{payload: accountPayload{}, want: []string{"id", "providerId,omitempty", "importProfileId,omitempty"}},
		{payload: accountUpdatePayload{}, want: []string{"id", "providerId", "importProfileId"}},
		{payload: attachmentPayload{}, want: []string{"id"}},
		{payload: categoryPayload{}, want: []string{"id", "parentId,omitempty"}},
		{payload: categoryUpdatePayload{}, want: []string{"parentId,omitempty"}},
		{payload: categoryMovePayload{}, want: []string{"targetParentId"}},
		{payload: positionPayload{}, want: []string{"id", "accountId", "instrumentId"}},
		{payload: lotPayload{}, want: []string{"id", "tradeId", "accountId", "instrumentId"}},
		{payload: tradePayload{}, want: []string{"id", "transactionId", "accountId", "instrumentId"}},
		{payload: incomeExpenseEntry{}, want: []string{"id", "ParentId"}}, // the UI reads ParentId with a capital P
		{payload: transactionPayload{}, want: []string{"id", "accountId", "categoryId"}},
		{payload: entryUpdatePayload{}, want: []string{"accountId", "categoryId"}},
	}
	for _, tt := range tests {
		typ := reflect.TypeOf(tt.payload)
		t.Run(typ.Name(), func(t *testing.T) {
			var got []string
			for i := range typ.NumField() {
				got = append(got, typ.Field(i).Tag.Get("json"))
			}
			for _, name := range tt.want {
				if !slices.Contains(got, name) {
					t.Errorf("no field with the JSON name %q in %v", name, got)
				}
			}
		})
	}
}
