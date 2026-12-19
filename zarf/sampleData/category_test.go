package main

import "testing"

func TestCreateCategoryInvalidURL(t *testing.T) {
	if _, err := createCategory("http://[::1", "expense", Category{Name: "food"}); err == nil {
		t.Error("got no error for an invalid base URL")
	}
}
