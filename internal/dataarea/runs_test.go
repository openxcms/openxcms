package dataarea

import (
	"strings"
	"testing"
	"time"
)

func TestRunSchedule(t *testing.T) {
	hourly := RunSchedule{Frequency: "hourly", At: "00:15", Attempts: 1}
	repeat := RunSchedule{Frequency: "daily", At: "05:30", Retry: true, Attempts: 4, Wait: 5, Backoff: true}
	for want, plans := range map[string][]RunSchedule{
		"": {hourly, repeat, {Frequency: "off", Attempts: 1}, {Frequency: "weekly", At: "09:00", Weekday: 3, Attempts: 1},
			{Frequency: "monthly", At: "09:00", Weekday: 1, Ordinal: -1, Retry: true, Attempts: 10, Wait: 1}},
		"frequency": {{Frequency: "now", At: "09:00", Attempts: 1}, {}},
		"at": {{Frequency: "hourly", At: "01:15", Attempts: 1}, {Frequency: "hourly", At: "00:60", Attempts: 1}, {Frequency: "daily", Attempts: 1},
			{Frequency: "daily", At: "24:00", Attempts: 1}, {Frequency: "weekly", At: "09:00", Weekday: 7, Attempts: 1}, {Frequency: "monthly", At: "09:00", Attempts: 1}},
		"retry":    {{Frequency: "off"}, {Frequency: "off", Attempts: 1, Wait: 5}, {Frequency: "off", Attempts: 1, Backoff: true}},
		"attempts": {{Frequency: "off", Retry: true, Attempts: 1, Wait: 5}, {Frequency: "off", Retry: true, Attempts: 11, Wait: 5}},
		"wait": {{Frequency: "off", Retry: true, Attempts: 2}, {Frequency: "off", Retry: true, Attempts: 2, Wait: 1441},
			{Frequency: "off", Retry: true, Attempts: 10, Wait: 1440, Backoff: true}},
	} {
		for _, plan := range plans {
			if got := plan.problem(); got != want {
				t.Errorf("%+v: %q, want %q", plan, got, want)
			}
		}
	}
	for i, want := range []time.Duration{5, 10, 20} {
		if got := repeat.pause(i + 1); got != want*time.Minute {
			t.Errorf("back-off %d: %v", i+1, got)
		}
	}
	repeat.Backoff = false
	if repeat.pause(3) != 5*time.Minute {
		t.Error("fixed wait")
	}
	zone, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	// Hourly runs go on through both clock changes, once an hour.
	for after, want := range map[string]string{
		"2026-06-01T10:14:59-07:00": "2026-06-01T10:15:00-07:00", "2026-06-01T10:15:00-07:00": "2026-06-01T11:15:00-07:00",
		"2026-11-01T01:20:00-07:00": "2026-11-01T01:15:00-08:00", "2026-03-08T01:20:00-08:00": "2026-03-08T03:15:00-07:00",
	} {
		if got := hourly.next(at(after), zone); !got.Equal(at(want)) {
			t.Errorf("after %s: %v", after, got)
		}
	}
	if got := repeat.next(at("2026-06-01T05:30:00-07:00"), zone); !got.Equal(at("2026-06-02T05:30:00-07:00")) {
		t.Errorf("daily: %v", got)
	}
}

func TestParty(t *testing.T) {
	sftp := party{Organization: "Example Jail", Email: "desk@jail.example.invalid", Mechanism: "sftp", Host: "sftp.example.invalid", Port: 22, Path: "/in", Username: "court", Credential: "kv/demo/jail"}
	link := party{Organization: "Example Agency", Email: "desk@agency.example.invalid", Mechanism: "link", ExpiresHours: 72}
	rest := party{Organization: "Example Provider", Mechanism: "rest", Endpoint: "https://court.example.invalid/in", Auth: "oauth", Credential: "kv/demo/provider"}
	check := func(p party, direction, want string) {
		t.Helper()
		if got := p.problem(direction); got != want {
			t.Errorf("%s %+v: %q, want %q", direction, p, got, want)
		}
	}
	check(sftp, outgoing, "")
	check(sftp, incoming, "")
	check(link, outgoing, "")
	check(rest, incoming, "")
	check(link, incoming, "mechanism")
	check(rest, outgoing, "mechanism")
	check(party{Organization: "Example"}, outgoing, "mechanism")
	for want, change := range map[string]func(*party){
		"organization": func(p *party) { p.Organization = " " },
		"contact":      func(p *party) { p.Contact = "a\nb" },
		"email":        func(p *party) { p.Email = "Desk <desk@example.invalid>" },
		"host":         func(p *party) { p.Host = "sftp://example.invalid" },
		"port":         func(p *party) { p.Port = 70000 },
		"path":         func(p *party) { p.Path = "" },
		"username":     func(p *party) { p.Username = "" },
		"credential":   func(p *party) { p.Credential = "-----BEGIN PRIVATE KEY-----" },
		"mechanism":    func(p *party) { p.Endpoint = "https://example.invalid" },
	} {
		p := sftp
		change(&p)
		check(p, outgoing, want)
	}
	for _, endpoint := range []string{"http://example.invalid", "https://user:pw@example.invalid", "https://example.invalid/?key=1", "https://", "https://example.invalid/" + strings.Repeat("a", 500)} {
		p := rest
		p.Endpoint = endpoint
		check(p, incoming, "endpoint")
	}
	rest.Auth = "none"
	check(rest, incoming, "auth")
	link.Email = ""
	check(link, outgoing, "email")
	link.Email, link.ExpiresHours = "desk@agency.example.invalid", 721
	check(link, outgoing, "expiresHours")
}

// The example setup passes the checks a System Admin's own input does, and
// a simulated attempt always comes out the same.
func TestDemos(t *testing.T) {
	due := time.Date(2026, 6, 1, 12, 15, 0, 0, time.UTC)
	failed := 0
	for _, d := range demos {
		if d.party.problem(d.direction) != "" || d.schedule.problem() != "" || !strings.Contains(d.party.Organization+d.party.Email, "example.invalid") {
			t.Errorf("%s %s", d.id, d.direction)
		}
		for i := range 200 {
			at := due.Add(time.Duration(i) * time.Hour)
			got := Simulate(d.id, d.direction, at, 1)
			if got != Simulate(d.id, d.direction, at, 1) || got.Took <= 0 || (got.Problem != "") != (got.Records == 0) {
				t.Fatalf("%+v", got)
			}
			if got.Problem != "" {
				failed++
			}
		}
	}
	if failed < 60 || failed > 200 { // of 1,000, at about 12%
		t.Errorf("%d failures", failed)
	}
}
