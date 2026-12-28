package csvimport

import "testing"

func TestMatcher(t *testing.T) {
	matcher := NewMatcher([]CategoryRule{
		{CategoryID: 1, CategoryName: "Shopping", Type: TypeExpense, Patterns: []CategoryPattern{{Pattern: "AMAZON"}}},
		{CategoryID: 2, CategoryName: "Subscriptions", Type: TypeExpense, Patterns: []CategoryPattern{{Pattern: "AMAZON PRIME"}, {Pattern: "NETFLIX"}}},
		{CategoryID: 3, CategoryName: "Refunds", Type: TypeIncome, Patterns: []CategoryPattern{{Pattern: "amazon"}}},
		{CategoryID: 4, CategoryName: "Taxi", Type: TypeExpense, Patterns: []CategoryPattern{{Pattern: "^UBER", IsRegex: true}, {Pattern: "UBER TRIP"}}},
		{CategoryID: 5, CategoryName: "Broken", Type: TypeExpense, Patterns: []CategoryPattern{{Pattern: "[", IsRegex: true}}},
		{CategoryID: 6, CategoryName: "Travel", Type: TypeExpense, Patterns: []CategoryPattern{{Pattern: "trip"}}},
	})

	for _, tc := range []struct {
		name        string
		description string
		txType      string
		want        CategoryMatch
	}{
		{"no match", "bakery", TypeExpense, CategoryMatch{}},
		{"an invalid regex matches nothing", "[", TypeExpense, CategoryMatch{}},
		{"text ignores case", "payment amazon eu", TypeExpense, CategoryMatch{CategoryID: 1}},
		{"regex", "UBER EATS", TypeExpense, CategoryMatch{CategoryID: 4}},
		{"regex keeps case", "uber eats", TypeExpense, CategoryMatch{}},
		{"only the categories of the type", "AMAZON PRIME", TypeIncome, CategoryMatch{CategoryID: 3}},
		{"two categories", "AMAZON PRIME", TypeExpense, CategoryMatch{
			Conflict: "Matches Shopping (AMAZON) and Subscriptions (AMAZON PRIME)",
		}},
		{"two patterns in a conflict", "UBER TRIP", TypeExpense, CategoryMatch{
			Conflict: "Matches Taxi (^UBER, UBER TRIP) and Travel (trip)",
		}},
		{"three categories", "AMAZON PRIME trip", TypeExpense, CategoryMatch{
			Conflict: "Matches Shopping (AMAZON), Subscriptions (AMAZON PRIME) and Travel (trip)",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := matcher.Match(tc.description, tc.txType); got != tc.want {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

// Two patterns of one category are no conflict.
func TestMatcher_TwoPatternsOfOneCategory(t *testing.T) {
	matcher := NewMatcher([]CategoryRule{{
		CategoryID: 4, CategoryName: "Taxi", Type: TypeExpense,
		Patterns: []CategoryPattern{{Pattern: "^UBER", IsRegex: true}, {Pattern: "UBER TRIP"}},
	}})
	if got, want := matcher.Match("UBER TRIP", TypeExpense), (CategoryMatch{CategoryID: 4}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
