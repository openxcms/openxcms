package api

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"openxcms/internal/calendar"
	"openxcms/internal/forms"
	"openxcms/internal/intake"
)

const celiaID = "5e8a1c3d-7b2f-4d9e-b4a6-3c1e9f7d2b33"

func losAngeles(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// An address search needs a house number and part of a street's name.
func TestAddressQueryText(t *testing.T) {
	for _, tc := range []struct {
		name, q string
		want    bool
	}{
		{"number and street", "1420 Alder", true},
		{"two letters are too few", "12 ab", false},
		{"commas and points are not letters", "1, a. b.", false},
		{"three initials count", "7 N.W. A", true},
		{"a street without a number", "Alder Street", false},
		{"a postal code alone", "95014", false},
		{"digits of another script are not a house number", "１４ Alder", false},
		{"a street in another script", "5 日本町", true},
		{"the number may come last", "Alder 9", true},
		{"nothing", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := AddressQuery(tc.q); got != tc.want {
				t.Errorf("AddressQuery(%q) = %v", tc.q, got)
			}
		})
	}
}

// Every word is matched literally at the start of a word: what a person
// types is never an expression.
func TestWordsPatternText(t *testing.T) {
	for _, tc := range []struct {
		name, q, text string
		want          bool
	}{
		{"the start of a word", "SMI", "john smith", true},
		{"not the middle of a word", "mith", "john smith", false},
		{"words in any order", "smith jo", "john smith", true},
		{"every word is needed", "smith mary", "john smith", false},
		{"a point is a point", "a.b", "axb", false},
		{"a point matches itself", "a.b", "the a.b company", true},
		{"plus signs", "c++", "c++ builders", true},
		{"an open parenthesis alone", "(smith", "estate (smith)", true},
		{"alternation is text", "smith|jones", "jones", false},
		{"a caret does not anchor", "^john", "john smith", false},
		{"a digit class is text", `\d`, "room 5", false},
		{"a backslash matches itself", `\d`, `path \d here`, true},
		{"repetition is text", "a{3}", "aaa", false},
		{"a character class is text", "[js]", "john", false},
		{"a dollar amount", "$500", "paid $500 today", true},
		{"a star is not everything", "*", "john smith", false},
		{"after an apostrophe", "brien", "mary o'brien", true},
		{"after a digit is not a new word", "st", "1st avenue", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := true
			for _, p := range wordsPattern(tc.q) {
				re, err := regexp.Compile(p)
				if err != nil {
					t.Fatalf("%q gives a broken pattern %q: %v", tc.q, p, err)
				}
				got = got && re.MatchString(tc.text)
			}
			if got != tc.want {
				t.Errorf("%q in %q: %v", tc.q, tc.text, got)
			}
		})
	}
	t.Run("blank text asks for nothing", func(t *testing.T) {
		if p := wordsPattern(" \t\n "); p != nil {
			t.Errorf("%q", p)
		}
	})
}

// Codes and names as people read them.
func TestReadableNames(t *testing.T) {
	for _, tc := range []struct {
		name string
		f    func(string) string
		in   string
		want string
	}{
		{"a code with several words", humanize, "court_visitor_report", "Court visitor report"},
		{"an empty code", humanize, "", ""},
		{"an acronym keeps its capitals", humanize, "ADA_request", "ADA request"},
		{"a first letter with an accent stays whole", humanize, "élan_vital", "Élan vital"},
		{"a first character without a capital", humanize, "2nd_account", "2nd account"},
		{"a name in camel case", words, "courtVisitor", "Court visitor"},
		{"both styles in one name", words, "access_breakGlass", "Access break glass"},
		{"a capital with an accent starts a word", words, "caseÉtat", "Case état"},
		{"a first letter with a tilde", words, "ñandú", "Ñandú"},
		{"no name", words, "", ""},
		{"a known command area", commandArea, "role", "User Admin: roles"},
		{"navigation commands", commandArea, "go", "Navigation"},
		{"an area nobody named", commandArea, "breakGlass", "Break glass"},
		{"a screen that does not exist", viewLabel, "nowhere", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.f(tc.in); got != tc.want {
				t.Errorf("%q: %q, want %q", tc.in, got, tc.want)
			}
		})
	}
	t.Run("the three User Admin screens say so", func(t *testing.T) {
		for _, id := range []string{usersView, groupsView, rolesView} {
			if l := viewLabel(id); !strings.HasPrefix(l, "User Admin: ") || l == "User Admin: " {
				t.Errorf("%s: %q", id, l)
			}
		}
		if l := viewLabel("cases"); l == "" || strings.HasPrefix(l, "User Admin") {
			t.Errorf("cases: %q", l)
		}
	})
	t.Run("how many of how many", func(t *testing.T) {
		for want, n := range map[string][2]int{"None": {0, 7}, "All fields": {7, 7}, "12 of 1000": {12, 1000}} {
			if got := countOf(n[0], n[1]); got != want {
				t.Errorf("%v: %q", n, got)
			}
		}
		if got := countOf(0, 0); got != "None" {
			t.Errorf("none of none: %q", got)
		}
	})
	t.Run("yes and no", func(t *testing.T) {
		if yes(true)+yes(false) != "YesNo" {
			t.Error(yes(true), yes(false))
		}
	})
	t.Run("a leap day in a hearing's label", func(t *testing.T) {
		if got := sessionLabel("Dept 9", time.Date(2028, 2, 29, 9, 0, 0, 0, time.UTC)); got != "Dept 9 · Tue 29 Feb" {
			t.Errorf("%q", got)
		}
	})
}

// A month runs from its first midnight to the next month's, in the court's
// own time.
func TestMonthSpanText(t *testing.T) {
	loc := losAngeles(t)
	now := time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC) // still December in the court
	for _, tc := range []struct{ name, given, from, to string }{
		{"now is the court's month, not UTC's", "now", "2026-12-01T00:00:00-08:00", "2027-01-01T00:00:00-08:00"},
		{"a leap February", "2028-02-29", "2028-02-01T00:00:00-08:00", "2028-03-01T00:00:00-08:00"},
		{"the clocks change inside the month", "2027-11-20", "2027-11-01T00:00:00-07:00", "2027-12-01T00:00:00-08:00"},
		{"the last day of a year", "2027-12-31", "2027-12-01T00:00:00-08:00", "2028-01-01T00:00:00-08:00"},
		{"a day the month lacks", "2027-02-29", "", ""},
		{"a month without its zero", "2027-3-01", "", ""},
		{"now is not a word in capitals", "NOW", "", ""},
		{"a date with a time", "2027-03-01T00:00", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			from, to, ok := monthSpan(tc.given, now, loc)
			if ok != (tc.from != "") {
				t.Fatalf("ok = %v", ok)
			}
			if ok && (from.Format(time.RFC3339) != tc.from || to.Format(time.RFC3339) != tc.to) {
				t.Errorf("%s to %s", from.Format(time.RFC3339), to.Format(time.RFC3339))
			}
		})
	}
}

func TestZonedText(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"summer time", "2027-07-04T09:00:00America/New_York", "2027-07-04T09:00:00-04:00"},
		{"an offset of 45 minutes", "2027-07-04T09:00:00Asia/Kathmandu", "2027-07-04T09:00:00+05:45"},
		{"summer in the south", "2027-01-04T09:00:00Australia/Lord_Howe", "2027-01-04T09:00:00+11:00"},
		{"no zone is UTC", "2027-07-04T09:00:00", "2027-07-04T09:00:00Z"},
		{"a date alone is left alone", "2027-07-04", "2027-07-04"},
		{"a zone nobody knows", "2027-07-04T09:00:00Mars/Olympus", "2027-07-04T09:00:00Mars/Olympus"},
		{"a month that is not one", "2027-13-04T09:00:00UTC", "2027-13-04T09:00:00UTC"},
		{"a zone cannot be a path", "2027-07-04T09:00:00../../etc/passwd", "2027-07-04T09:00:00../../etc/passwd"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := zoned(tc.in); got != tc.want {
				t.Errorf("%q: %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestRecordAddresses(t *testing.T) {
	for _, tc := range []struct{ name, got, want string }{
		{"a party", rowPath("party", "p1"), "/api/v1/parties/p1"},
		{"a task", rowPath("task", "filing-9"), "/api/v1/tasks/filing-9"},
		{"a hearing", rowPath("hearing", "h1"), "/api/v1/hearings/h1"},
		{"anything else is a case", rowPath("court_case", "c1"), "/api/v1/cases/c1"},
		{"a withdrawn hearing", withdrawnKey("hearing", "h1"), "hearing/h1"},
		{"a withdrawn case", withdrawnKey("court_case", "c1"), "court_case/c1"},
		{"a filing's task in the workspace", workspaceID("task", "9"), "filing-9"},
		{"a case keeps its own ID", workspaceID("court_case", "9"), "9"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("%q, want %q", tc.got, tc.want)
			}
		})
	}
	t.Run("a bookmark's group", func(t *testing.T) {
		if bookmarkGroup("court_case") != 0 || bookmarkGroup("account") != 4 || bookmarkGroup("court_order") != -1 {
			t.Error(bookmarkGroup("court_case"), bookmarkGroup("account"), bookmarkGroup("court_order"))
		}
	})
	t.Run("an empty date is no date", func(t *testing.T) {
		if nullableDate("") != nil || nullableDate("2027-01-01") != "2027-01-01" {
			t.Error("nullableDate")
		}
	})
	t.Run("a list holds whole words only", func(t *testing.T) {
		if contains([]string{"judge", "clerk"}, "jud") || !contains([]string{"judge", "clerk"}, "clerk") || contains(nil, "") {
			t.Error("contains")
		}
	})
	t.Run("a conflict names its command", func(t *testing.T) {
		if o := conflictOutcome("c-7"); o.CommandID != "c-7" || o.Outcome != "conflict" || !strings.Contains(o.Reason, "different content") {
			t.Errorf("%+v", o)
		}
	})
}

// What a command points at. A target is an ID and nothing else, written one
// way however it was sent.
func TestCommandTargets(t *testing.T) {
	target := func(kv ...string) wireCommand {
		c := wireCommand{Type: "x.do", Target: map[string]string{}}
		for i := 0; i < len(kv); i += 2 {
			c.Target[kv[i]] = kv[i+1]
		}
		return c
	}
	filing := "0c9e3b7d-5a1f-4e2c-9b8d-6e4a2f8c1b99"
	for _, tc := range []struct {
		name string
		f    route
		c    wireCommand
		key  string // empty when the target is refused
	}{
		{"an account in capitals and braces", onAccount, target("userId", "{"+strings.ToUpper(celiaID)+"}"), "account:" + celiaID},
		{"an account chosen from a list", onAccount, target("list", celiaID), "account:" + celiaID},
		{"the named target wins over the list", onAccount, target("userId", celiaID, "list", filing), "account:" + celiaID},
		{"an account that is a name", onAccount, target("userId", "celia"), ""},
		{"a group without dashes", onGroup, target("groupId", strings.ReplaceAll(celiaID, "-", "")), "group:" + celiaID},
		{"a group missing a digit", onGroup, target("groupId", celiaID[:35]), ""},
		{"a role", onRole, target("role", "night_clerk_2"), "role:night_clerk_2"},
		{"a role with a capital", onRole, target("role", "Judge"), ""},
		{"a role with SQL in it", onRole, target("role", "clerk';--"), ""},
		{"a role of 60 letters", onRole, target("role", strings.Repeat("a", 60)), "role:" + strings.Repeat("a", 60)},
		{"a role of 61 letters", onRole, target("role", strings.Repeat("a", 61)), ""},
		{"a role with a line break after it", onRole, target("role", "clerk\n"), ""},
		{"a case by its ID", onCaseID, target("caseId", celiaID), celiaID},
		{"a case with something beside it", onCaseID, target("caseId", celiaID, "list", filing), ""},
		{"a case from a list", onCase, target("list", celiaID), celiaID},
		{"the case a filing opened", onCase, target("list", "filing-"+filing), intake.CaseIDFor(uuid.MustParse(filing)).String()},
		{"a filing that is not an ID", onCase, target("list", "filing-7"), ""},
		{"a case that is a number", onCase, target("list", "GC-2027-000001"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key, _, err := tc.f("me", tc.c)
			if (err == nil) != (tc.key != "") || key != tc.key {
				t.Errorf("%q, %v; want %q", key, err, tc.key)
			}
		})
	}
	t.Run("a filing's task needs its prefix", func(t *testing.T) {
		if _, got, err := filingTask("me", target("list", "filing-"+filing)); err != nil || got.(filingTaskTarget).FilingID.String() != filing {
			t.Errorf("%v %v", got, err)
		}
		for _, bad := range []string{filing, "filing-", "Filing-" + filing} {
			if _, _, err := filingTask("me", target("list", bad)); err == nil {
				t.Errorf("%q accepted", bad)
			}
		}
	})
	t.Run("a bookmark's row is in its input", func(t *testing.T) {
		table, id, _ := annotationTarget(wireCommand{Type: "bookmark.set", Target: map[string]string{"list": "wrong"}, Input: json.RawMessage(`{"table":"party","row":"p9"}`)})
		if table != "party" || id != "p9" {
			t.Error(table, id)
		}
	})
	t.Run("pausing is always about a task", func(t *testing.T) {
		table, id, _ := annotationTarget(wireCommand{Type: "task.pause", Target: map[string]string{"list": "t1"}, Input: json.RawMessage(`{"table":"party"}`)})
		if table != "task" || id != "t1" {
			t.Error(table, id)
		}
	})
	t.Run("a table that is not text", func(t *testing.T) {
		if table, id, _ := annotationTarget(wireCommand{Type: "note.add", Input: json.RawMessage(`{"table":7}`)}); table+id != "" {
			t.Error(table, id)
		}
	})
}

func TestPreviewAndFlagText(t *testing.T) {
	names := map[string]string{"u1": "Rosa", "u2": "José", "g1": "Probate clerks"}
	for _, tc := range []struct{ name, got, want string }{
		{"80 characters fit", preview(strings.Repeat("ñ", 80)), strings.Repeat("ñ", 80)},
		{"81 are cut between characters", preview(strings.Repeat("⚖", 81)), strings.Repeat("⚖", 80) + "…"},
		{"a cut never halves a character of four bytes", preview(strings.Repeat("a", 79) + "𝔸𝔹"), strings.Repeat("a", 79) + "𝔸…"},
		{"a note without a flag", storedNote{Users: []string{"u1"}}.tag(names), ""},
		{"a flag for everyone", storedNote{Flag: true}.tag(names), "Flagged to everyone"},
		{"people come before groups", storedNote{Flag: true, Users: []string{"u2", "u1"}, Groups: []string{"g1"}}.tag(names), "Flagged to José, Rosa, Probate clerks"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("%q, want %q", tc.got, tc.want)
			}
		})
	}
	t.Run("tagging does not change the list of people", func(t *testing.T) {
		users := append(make([]string, 0, 4), "u1")
		storedNote{Flag: true, Users: users, Groups: []string{"g1"}}.tag(names)
		if got := users[:2][1]; got != "" {
			t.Errorf("the group was written behind the people: %q", got)
		}
	})
}

// The words around setting a task aside and clearing a concern.
func TestReasonsText(t *testing.T) {
	today := calendar.MustDate("2027-03-01")
	for _, tc := range []struct{ name, until, reason, why string }{
		{"90 days ahead", "2027-05-30", "", ""},
		{"91 days ahead", "2027-05-31", "", "at most 90 days"},
		{"today is not later", "2027-03-01", "", "after today"},
		{"a day in words", "next Friday", "", "Choose the day"},
		{"500 characters of two bytes", "2027-03-02", strings.Repeat("ñ", 500), ""},
		{"501 characters", "2027-03-02", strings.Repeat("ñ", 501), "500 characters"},
		{"spaces around do not count", "2027-03-02", "  " + strings.Repeat("a", 500) + "\n", ""},
	} {
		t.Run("pause: "+tc.name, func(t *testing.T) {
			_, _, why := PauseInput(map[string]any{"until": tc.until, "reason": tc.reason}, today)
			if (why == "") != (tc.why == "") || !strings.Contains(why, tc.why) {
				t.Errorf("%q, want %q", why, tc.why)
			}
		})
	}
	for _, tc := range []struct{ name, code, reason, why string }{
		{"a known shape", "period_gap", " seen ", ""},
		{"a capital in the code", "Period_gap", "seen", "Choose what"},
		{"a digit in the code", "gap2", "seen", "Choose what"},
		{"a code of 61 letters", strings.Repeat("a", 61), "seen", "Choose what"},
		{"a reason of spaces", "period_gap", " \t ", "Say why"},
		{"a reason too long", "period_gap", strings.Repeat("é", MaxAnnotationRunes+1), "500 characters"},
	} {
		t.Run("concern: "+tc.name, func(t *testing.T) {
			_, reason, why := ConcernInput(map[string]any{"concern": tc.code, "reason": tc.reason})
			if (why == "") != (tc.why == "") || !strings.Contains(why, tc.why) || reason != strings.TrimSpace(tc.reason) {
				t.Errorf("%q %q, want %q", reason, why, tc.why)
			}
		})
	}
}

// A card number never enters the system, wherever someone types it.
func TestSafePaymentText(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"a card number in the payer's name", `{"amount":"5","payerName":"Ann 4111 1111 1111 1111"}`, false},
		{"twelve digits with mixed separators", `{"amount":"5","checkNumber":"12-34 56--78 90 12"}`, false},
		{"eleven digits are a long check number", `{"amount":"5","checkNumber":"12345678901"}`, true},
		{"letters break a run of digits", `{"amount":"5","processorTransactionId":"123456a789012"}`, true},
		{"the last four with a letter", `{"amount":"5","cardLast4":"12a4"}`, false},
		{"an empty last four", `{"amount":"5","cardLast4":""}`, true},
		{"a field nobody asked for", `{"amount":"5","cvv":"123"}`, false},
		{"a field that is null", `{"amount":"5","method":null}`, false},
		{"an amount that is a number", `{"amount":5}`, false},
		{"no amount", `{"method":"cash"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := safePayment(json.RawMessage(tc.body)); got != tc.want {
				t.Errorf("%s: %v", tc.body, got)
			}
		})
	}
}

func TestCalendarFilterText(t *testing.T) {
	at := time.Date(2027, 3, 1, 23, 30, 0, 0, losAngeles(t)) // already 2 March in UTC
	for _, tc := range []struct {
		name, query string
		read, keep  bool
	}{
		{"nothing asked", "", true, true},
		{"the court's day, not UTC's", "to=2027-03-01", true, true},
		{"from the next day", "from=2027-03-02", true, false},
		{"another judge", "judge=u2", true, false},
		{"a courtroom with a space", "courtroom=Dept+9", true, true},
		{"a courtroom's name is exact", "courtroom=Dept", true, false},
		{"an impossible day", "from=2027-02-30", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, err := url.ParseQuery(tc.query)
			if err != nil {
				t.Fatal(err)
			}
			f, ok := parseCalendarFilters(q)
			if ok != tc.read || (ok && f.keep("u1", "Dept 9", at) != tc.keep) {
				t.Errorf("%+v %v", f, ok)
			}
		})
	}
}

func TestPacketNamesAndSecrets(t *testing.T) {
	lib, err := forms.Load("../../definitions/forms")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: Config{Forms: lib}}
	if s.packetTitle("GC-PETITION-PACKET") != "Ask for a guardian or conservator" || s.packetTitle("gc-petition-packet") != "gc-petition-packet" || (&Server{}).packetTitle("X") != "X" {
		t.Error("packetTitle")
	}
	v := viewer{ID: "u1", Roles: []string{"examiner"}}
	if !v.seesRestricted("u1") || v.seesRestricted("u2") || !(viewer{ID: "u3", Roles: []string{"judge", intake.RestrictedRole}}).seesRestricted("u2") {
		t.Error("seesRestricted")
	}
}
