// Package plaintext says whether text sent by a browser can be stored or
// searched for. PostgreSQL holds no null byte and no broken UTF-8, and
// answers either with an error that would look like an outage.
package plaintext

import (
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"
)

// OK reports whether the databases can hold s.
func OK(s string) bool { return utf8.ValidString(s) && !strings.ContainsRune(s, 0) }

// Address reports whether a request's path and query can be looked up.
func Address(r *http.Request) bool {
	if !OK(r.URL.Path) {
		return false
	}
	for name, values := range r.URL.Query() {
		if !OK(name) || !OK(strings.Join(values, "&")) {
			return false
		}
	}
	return true
}

// JSON reports whether raw is one JSON value whose texts can be stored.
func JSON(raw []byte) bool {
	var v any
	return json.Unmarshal(raw, &v) == nil && Value(v)
}

// Value reports whether every text in a decoded JSON value, its keys
// included, can be stored.
func Value(v any) bool {
	switch x := v.(type) {
	case string:
		return OK(x)
	case []any:
		for _, e := range x {
			if !Value(e) {
				return false
			}
		}
	case map[string]any:
		for k, e := range x {
			if !OK(k) || !Value(e) {
				return false
			}
		}
	}
	return true
}

// Cut is the first n characters of s.
func Cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
