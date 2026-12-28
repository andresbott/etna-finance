package csvimport

import (
	"context"
	"testing"
)

func TestWipeData(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	// Create a profile
	p := validProfile()
	_, err := store.CreateProfile(ctx, p)
	if err != nil {
		t.Fatalf("unexpected error creating profile: %v", err)
	}

	setPatterns(t, store, 5, CategoryPattern{Pattern: "TEST"})

	// Verify data exists
	profiles, err := store.ListProfiles(ctx)
	if err != nil {
		t.Fatalf("unexpected error listing profiles: %v", err)
	}
	if len(profiles) == 0 {
		t.Fatal("expected at least one profile before wipe")
	}

	// Wipe data
	err = store.WipeData(ctx)
	if err != nil {
		t.Fatalf("unexpected error wiping data: %v", err)
	}

	// Assert all lists are empty
	profiles, err = store.ListProfiles(ctx)
	if err != nil {
		t.Fatalf("unexpected error listing profiles after wipe: %v", err)
	}
	if len(profiles) != 0 {
		t.Fatalf("expected 0 profiles after wipe, got %d", len(profiles))
	}
	assertPatterns(t, store, map[uint][]CategoryPattern{})
}
