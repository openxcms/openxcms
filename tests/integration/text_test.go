package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// PostgreSQL stores neither a null byte nor a broken character. Whoever
// sends one, signed in or not, is told so or finds nothing: never a server
// error, which would read as an outage.
func TestTextTheDatabaseCannotHold(t *testing.T) {
	wp := newWritePath(t)
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	base := startAPI(t, wp)
	clerk := wp.client(t, base, rosaU)
	public := wp.client(t, base, "")
	for _, bad := range []string{"%00", "Ros%00a", "%FF", "ros%C3", "%ED%A0%80", strings.Repeat("%C3%B1", 201), "a" + strings.Repeat("%E5%AD%97", 100)} {
		for _, c := range []struct {
			who  *apiClient
			path string
		}{
			{public, "/public/search?q=" + bad},
			{public, "/public/search?limit=suggest&q=" + bad},
			{public, "/public/search/advanced?type=case&q=smith&county=" + bad},
			{public, "/public/search/advanced?type=" + bad},
			{public, "/public/search/advanced?type=party&from=" + bad},
			{public, "/public/cases/" + bad},
			{clerk, "/search?q=" + bad},
			{clerk, "/case-lists/recent/cases?judge=" + bad},
			{clerk, "/case-lists/recent/cases?status=" + bad + "&county=" + bad},
			{clerk, "/case-lists/recent/cases?from=" + bad},
			{clerk, "/case-lists/" + bad + "/cases"},
			{clerk, "/cases/" + bad},
			{clerk, "/reports/caseload?judge=" + bad},
			{clerk, "/calendars/" + bad + "/settings?judge=" + bad},
			{clerk, "/hearing-week?week=" + bad},
			{clerk, "/admin/search?kind=user&q=" + bad},
		} {
			if code := c.who.do("GET", c.path, "", nil, nil); code >= 500 {
				t.Errorf("%s: %d", c.path[:min(len(c.path), 90)], code)
			}
		}
	}
	caseID, _ := openCase(t, wp, wp.client(t, base, celia), clerk, wp.client(t, base, configManager))
	for i, text := range []string{`a\u0000b`, `\ud800`, `\udc00\ud800`} {
		for _, body := range []string{
			`{"type":"hearing.set","requestId":"nul-h-%d","target":{"list":"%s"},"input":{"title":"%s"}}`,
			`{"type":"note.add","requestId":"nul-n-%d","target":{"list":"%s"},"input":{"text":"%s","table":"court_case"}}`,
			`{"type":"annotation.set","requestId":"nul-a-%d","target":{"list":"%s"},"input":{"column":"caption","table":"court_case","text":"%s"}}`,
			`{"type":"hearing.set","requestId":"nul-k-%d","target":{"list":"%s"},"input":{"%s":1}}`,
			`{"type":"hearing.set","requestId":"nul-t-%d","target":{"list":"%s","other":"%s"}}`,
			`{"type":"hearing.set","requestId":"nul%[1]d%[3]s","target":{"list":"%[2]s"}}`,
		} {
			body = fmt.Sprintf(body, i, caseID, text)
			var out json.RawMessage
			code := clerk.do("POST", "/commands", "application/json", []byte(body), &out)
			if want := map[bool]int{true: http.StatusBadRequest, false: http.StatusAccepted}[i == 0]; code != want {
				t.Errorf("%s: %d %s", body, code, out)
			}
		}
	}
}

// The same for an attorney office: its searches, records, and notes.
func TestTextAnOfficeCannotHold(t *testing.T) {
	e := newOfficeEnv(t)
	_, as := e.office("Bufete Ñandú", elena)
	u := as(elena)
	for _, path := range []string{"/search?q=a%00b", "/search?q=%FF%FF", "/matters?q=%C3", "/matters?kind=%00", "/matters?member=%00", "/contacts?q=%00", "/matters/%00", "/records/contact?matter=%00",
		"/calendar?from=%00", "/calendar?member=%ED%A0%80", "/reports/%00"} {
		if code, _ := u.call("GET", path, nil); code != http.StatusBadRequest {
			t.Errorf("%s: %d", path, code)
		}
	}
	for _, bad := range []string{"a\x00b", "\x00"} {
		for _, body := range []map[string]any{
			{"requestId": "r" + bad, "values": map[string]any{"name": "Zoë"}},
			{"requestId": "r1", "values": map[string]any{"name": bad}},
			{"requestId": "r2", "values": map[string]any{"name": "Zoë", "x" + bad: "y"}},
			{"requestId": "r3", "matterId": bad, "values": map[string]any{"name": "Zoë"}},
		} {
			if code, out := u.call("POST", "/records/contact", body); code != http.StatusBadRequest && code != http.StatusUnprocessableEntity {
				t.Errorf("%q: %d %v", body, code, out)
			}
		}
		if code, out := u.call("POST", "/notes", map[string]any{"requestId": "n", "about": "matter", "rowId": uuid.NewString(), "body": bad}); code >= 500 || code < 400 {
			t.Errorf("a note of %q: %d %v", bad, code, out)
		}
	}
	// Half a character, sent as broken JSON escapes, is stored as the mark for one.
	out := u.add("contact", "", map[string]any{"name": "Zoë \xff Fictional"})
	if out["name"] != "Zoë \uFFFD Fictional" {
		t.Errorf("%q", out["name"])
	}
	if got := u.get("/contacts?q=Zo%C3%AB")["contacts"].([]any); len(got) != 1 {
		t.Errorf("%d contacts found", len(got))
	}
}
