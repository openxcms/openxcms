package dataarea

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"openxcms/internal/reports"
	"openxcms/internal/store"
)

func TestQueryText(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		want     bool
	}{
		{"a query over two lines", "\n SeLeCt\n1", true},
		{"a query with a named part", "WITH x AS (SELECT 1) SELECT * FROM x", true},
		{"one word is none", "select", false},
		{"a comment first", "-- select\nselect 1", false},
		{"a word that starts the same", "selection 1", false},
		{"a change", "DELETE FROM court_case", false},
		{"a parenthesis first", "(select 1)", false},
		{"nothing", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := isQuery(tc.in); got != tc.want {
				t.Errorf("%q: %v", tc.in, got)
			}
		})
	}
	for _, tc := range []struct {
		name string
		sql  string
		ok   bool
	}{
		{"an empty query means the original", "", true},
		{"spaces are not a query", "  ", false},
		{"a null byte", "select 1 \x00", false},
		{"longer than is kept", "select " + strings.Repeat("ñ", maxSQL), false},
	} {
		t.Run("kept: "+tc.name, func(t *testing.T) {
			if got := (&Catalog{}).validQuery("x", &tc.sql, nil); got != tc.ok {
				t.Errorf("%v", got)
			}
		})
	}
	t.Run("65 links are too many", func(t *testing.T) {
		if (&Catalog{}).validQuery("x", nil, make([]string, 65)) {
			t.Error("accepted")
		}
	})
	t.Run("a link to a field that is not there", func(t *testing.T) {
		if (&Catalog{}).validQuery("x", nil, []string{"a=b.c"}) {
			t.Error("accepted")
		}
	})
}

// Whom a court sends files to, or gets them from.
func TestPartnerText(t *testing.T) {
	sftp := party{Organization: "Fictional Archive", Mechanism: "sftp", Host: "files.example.test", Port: 22, Path: "/in", Username: "court", Credential: "kv/archive/key"}
	link := party{Organization: "Fictional Archive", Email: "in@example.test", Mechanism: "link", ExpiresHours: 24}
	rest := party{Organization: "Fictional Archive", Mechanism: "rest", Endpoint: "https://api.example.test/v1", Auth: "oauth", Credential: "kv/api"}
	for _, tc := range []struct {
		name, direction string
		p               party
		edit            func(*party)
		want            string
	}{
		{"a server", outgoing, sftp, func(*party) {}, ""},
		{"a link", outgoing, link, func(*party) {}, ""},
		{"a service", incoming, rest, func(*party) {}, ""},
		{"a link cannot bring files in", incoming, link, func(*party) {}, "mechanism"},
		{"a name of spaces", outgoing, sftp, func(p *party) { p.Organization = " " }, "organization"},
		{"a tab in the contact", outgoing, sftp, func(p *party) { p.Contact = "Ann\tLee" }, "contact"},
		{"a person's name in the address", outgoing, sftp, func(p *party) { p.Email = "Ann <a@example.test>" }, "email"},
		{"an option instead of a host", outgoing, sftp, func(p *party) { p.Host = "-oProxyCommand=x" }, "host"},
		{"a host that ends in a point", outgoing, sftp, func(p *party) { p.Host = "files." }, "host"},
		{"a port past the last", outgoing, sftp, func(p *party) { p.Port = 65536 }, "port"},
		{"a line break in the folder", outgoing, sftp, func(p *party) { p.Path = "/in\nrm" }, "path"},
		{"no user", outgoing, sftp, func(p *party) { p.Username = "" }, "username"},
		{"a password in place of a secret's name", outgoing, sftp, func(p *party) { p.Credential = "hunter2!" }, "credential"},
		{"a link with nobody to send it to", outgoing, link, func(p *party) { p.Email = "" }, "email"},
		{"a link that lasts over 30 days", outgoing, link, func(p *party) { p.ExpiresHours = 721 }, "expiresHours"},
		{"a link that carries a secret", outgoing, link, func(p *party) { p.Credential = "kv/x" }, "mechanism"},
		{"a service without encryption", incoming, rest, func(p *party) { p.Endpoint = "http://api.example.test" }, "endpoint"},
		{"a key in the service's address", incoming, rest, func(p *party) { p.Endpoint += "?key=1" }, "endpoint"},
		{"a password in the service's address", incoming, rest, func(p *party) { p.Endpoint = "https://a:b@api.example.test" }, "endpoint"},
		{"another way to sign in", incoming, rest, func(p *party) { p.Auth = "basic" }, "auth"},
		{"a host left from before", incoming, rest, func(p *party) { p.Host = "old.example.test" }, "mechanism"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := tc.p
			tc.edit(&p)
			if got := p.problem(tc.direction); got != tc.want {
				t.Errorf("%q, want %q", got, tc.want)
			}
		})
	}
}

func TestMailSettingsText(t *testing.T) {
	good := Email{Endpoint: "https://mail.example.test/send", Token: "t", From: "Court <court@example.test>", Origin: "https://court.example.test", Replica: &store.Replica{}}
	for _, tc := range []struct {
		name string
		edit func(*Email)
		ok   bool
	}{
		{"a sender with a name", func(*Email) {}, true},
		{"a sender without an address", func(e *Email) { e.From = "Court" }, false},
		{"a token in the address", func(e *Email) { e.Endpoint += "?token=1" }, false},
		{"a fragment on the site", func(e *Email) { e.Origin += "#x" }, false},
		{"a site without encryption", func(e *Email) { e.Origin = "http://court.example.test" }, false},
		{"a port and no host", func(e *Email) { e.Endpoint = "https://:443/" }, false},
		{"no token", func(e *Email) { e.Token = "" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := good
			tc.edit(&e)
			if err := e.Validate(); (err == nil) != tc.ok {
				t.Error(err)
			}
		})
	}
}

func TestReportNamesAndRows(t *testing.T) {
	t.Run("an original's ID never changes", func(t *testing.T) {
		ids := originalIDs()
		seen := map[string]bool{}
		for i, id := range ids {
			if u, err := uuid.Parse(id); err != nil || u.Version() != 5 || seen[id] || id != originalID(reports.IDs[i]) {
				t.Errorf("%s", id)
			}
			seen[id] = true
		}
		if originalID("a") == originalID("A") {
			t.Error("two templates share an ID")
		}
	})
	for _, tc := range []struct {
		name string
		a, b [][]any
		want bool
	}{
		{"another order", [][]any{{"a", 1}, {"b", 2}}, [][]any{{"b", 2}, {"a", 1}}, true},
		{"one row twice", [][]any{{"a"}, {"a"}}, [][]any{{"a"}, {"b"}}, false},
		{"a number and its text", [][]any{{"1"}}, [][]any{{1}}, false},
		{"text that looks like two values", [][]any{{`a" "b`}}, [][]any{{"a", "b"}}, false},
		{"one row more", [][]any{{"a"}}, [][]any{{"a"}, {"a"}}, false},
		{"no rows", nil, [][]any{}, true},
	} {
		t.Run("rows: "+tc.name, func(t *testing.T) {
			if got := sameRows(tc.a, tc.b); got != tc.want {
				t.Errorf("%v", got)
			}
		})
	}
	for _, tc := range []struct {
		name string
		s    Schedule
		ok   bool
	}{
		{"a time without its zero", Schedule{Frequency: "daily", At: "9:00"}, false},
		{"midnight is not 24:00", Schedule{Frequency: "daily", At: "24:00"}, false},
		{"a week has no fifth", Schedule{Frequency: "weekly", At: "09:00", Ordinal: 5}, false},
		{"the last of the month", Schedule{Frequency: "monthly", At: "23:59", Ordinal: -1}, true},
		{"a month needs which", Schedule{Frequency: "monthly", At: "09:00"}, false},
		{"another word for daily", Schedule{Frequency: "Daily", At: "09:00"}, false},
	} {
		t.Run("schedule: "+tc.name, func(t *testing.T) {
			if got := tc.s.valid(); got != tc.ok {
				t.Errorf("%v", got)
			}
		})
	}
}
