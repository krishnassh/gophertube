package services

import "testing"

func TestSuggestionsEmptyQuery(t *testing.T) {
	got, err := Suggestions("")
	if err != nil || got != nil {
		t.Fatalf("got %v, %v", got, err)
	}
}
