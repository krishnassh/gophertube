package services

import (
	"strings"
	"sync/atomic"
)

var country atomic.Value

// SetCountry chooses the region YouTube shows: search results, suggestions and
// what is available. code is a two-letter country code such as "US" or "IN".
func SetCountry(code string) {
	code = strings.ToUpper(code)
	if len(code) == 2 && code[0] >= 'A' && code[0] <= 'Z' && code[1] >= 'A' && code[1] <= 'Z' {
		country.Store(code)
	}
}

// Country is the chosen two-letter code, "US" until one is set.
func Country() string {
	if c, ok := country.Load().(string); ok {
		return c
	}
	return "US"
}
