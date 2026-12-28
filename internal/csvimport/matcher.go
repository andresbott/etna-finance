package csvimport

import (
	"fmt"
	"regexp"
	"strings"
)

// The types of a transaction and of a category. A category only matches transactions of its own type.
const (
	TypeIncome  = "income"
	TypeExpense = "expense"
)

// CategoryRule holds the patterns of a category, with what the Matcher needs to know about the category.
type CategoryRule struct {
	CategoryID   uint
	CategoryName string
	CategoryPath string // the names from the top level down, such as "Food / Other", for the text of a conflict
	Type         string // TypeIncome or TypeExpense
	Patterns     []CategoryPattern
}

// CategoryMatch is the result of a Matcher. Without a match both fields are empty. When several categories match, the
// category is 0 and Conflict tells the user which patterns collide.
type CategoryMatch struct {
	CategoryID uint
	Conflict   string
}

// Matcher finds the category of a transaction by its description.
type Matcher struct {
	rules []compiledRule
}

type compiledRule struct {
	CategoryRule
	matches []func(description string) bool // one per pattern
}

// NewMatcher compiles the patterns of the rules. A regex that does not compile matches nothing.
func NewMatcher(rules []CategoryRule) *Matcher {
	m := &Matcher{rules: make([]compiledRule, 0, len(rules))}
	for _, rule := range rules {
		compiled := compiledRule{CategoryRule: rule}
		for _, p := range rule.Patterns {
			compiled.matches = append(compiled.matches, p.compile())
		}
		m.rules = append(m.rules, compiled)
	}
	return m
}

func (p CategoryPattern) compile() func(string) bool {
	if !p.IsRegex {
		lower := strings.ToLower(p.Pattern)
		return func(description string) bool { return strings.Contains(strings.ToLower(description), lower) }
	}
	re, err := regexp.Compile(p.Pattern)
	if err != nil {
		return func(string) bool { return false }
	}
	return re.MatchString
}

// Match looks for the categories of type txType with a pattern that matches the description.
func (m *Matcher) Match(description, txType string) CategoryMatch {
	var categoryID uint
	var hits []string // one per category
	for _, rule := range m.rules {
		if rule.Type != txType {
			continue
		}
		var patterns []string
		for i, matches := range rule.matches {
			if matches(description) {
				patterns = append(patterns, rule.Patterns[i].Pattern)
			}
		}
		if len(patterns) > 0 {
			categoryID = rule.CategoryID
			hits = append(hits, fmt.Sprintf("%s (%s)", rule.CategoryPath, strings.Join(patterns, ", ")))
		}
	}
	if len(hits) < 2 {
		return CategoryMatch{CategoryID: categoryID}
	}
	last := len(hits) - 1
	return CategoryMatch{Conflict: "Matches " + strings.Join(hits[:last], ", ") + " and " + hits[last]}
}
