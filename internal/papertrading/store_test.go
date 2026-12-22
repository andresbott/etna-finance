package papertrading

import (
	"errors"
	"testing"
)

func assertValidation(t *testing.T, what string, err error) {
	t.Helper()
	var v ValidationError
	if !errors.As(err, &v) {
		t.Errorf("%s: got error %v, want a ValidationError", what, err)
	}
}

func TestNewStore_NeedsItsDependencies(t *testing.T) {
	if _, err := NewStore(nil, newMarket(), "CHF"); err == nil {
		t.Error("want an error without a database")
	}
	if _, err := NewStore(newTestStore(t, newMarket(), "2024-07-01").db, nil, "CHF"); err == nil {
		t.Error("want an error without market data")
	}
}

func TestScenarioCRUD(t *testing.T) {
	ctx := t.Context()
	s := newTestStore(t, newMarket(), "2024-07-01")

	sc, err := s.CreateScenario(ctx, " World ", "all of it")
	if err != nil {
		t.Fatal(err)
	}
	if sc.ID == 0 || sc.Name != "World" || sc.Description != "all of it" {
		t.Errorf("got %+v", sc)
	}
	_, err = s.CreateScenario(ctx, "  ", "")
	assertValidation(t, "empty name", err)
	_, err = s.CreateScenario(ctx, "World  ", "")
	assertValidation(t, "duplicate name", err)

	other := newScenario(t, s, "Other", buy(0, "2024-01-10", 1, 100))
	name, description := "World", "new text"
	_, err = s.UpdateScenario(ctx, other, ScenarioUpdate{Name: &name})
	assertValidation(t, "rename to a duplicate", err)
	got, err := s.UpdateScenario(ctx, other, ScenarioUpdate{Description: &description})
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Other" || got.Description != "new text" {
		t.Errorf("got %+v", got)
	}

	if err := s.DeleteScenario(ctx, other); err != nil {
		t.Fatal(err)
	}
	var left int64
	if err := s.db.Model(&dbTrade{}).Count(&left).Error; err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Errorf("got %d trades after the delete, want 0", left)
	}

	_, errUpdate := s.UpdateScenario(ctx, other, ScenarioUpdate{Name: &description})
	_, errTrades := s.ListTrades(ctx, other)
	_, errCreate := s.CreateTrade(ctx, other, buy(0, "2024-01-10", 1, 100))
	for what, err := range map[string]error{
		"update": errUpdate, "delete": s.DeleteScenario(ctx, other), "list trades": errTrades, "create trade": errCreate,
	} {
		if !errors.Is(err, ErrScenarioNotFound) {
			t.Errorf("%s of an unknown scenario: got error %v", what, err)
		}
	}
}
