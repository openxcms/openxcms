package dataarea

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEmailLink(t *testing.T) {
	const id = "01234567-89ab-4cde-8123-456789abcdef"
	const address = "staff@example.invalid"
	relay := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Idempotency-Key") != "example-run" || r.Header.Get("Authorization") != "Bearer example" {
			t.Error("missing mail headers")
		}
		var payload struct {
			From, Subject, Text string
			To                  []string
		}
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if dec.Decode(&payload) != nil || payload.Text != "https://example.invalid/data/#"+id || len(payload.To) != 1 || payload.To[0] != address || payload.Subject != "OPEN x CMS" {
			t.Error("unexpected mail contents")
		}
		w.WriteHeader(202)
	}))
	defer relay.Close()
	email := Email{Endpoint: relay.URL, Token: "example", From: "noreply@example.invalid", Origin: "https://example.invalid/"}
	if err := email.sendLink(t.Context(), relay.Client(), id, address, "example-run"); err != nil {
		t.Fatal(err)
	}
}
