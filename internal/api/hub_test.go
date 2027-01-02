package api

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"openxcms/internal/access"
	"openxcms/internal/calendar"
	"openxcms/internal/ledger"
	"openxcms/ui/roles"
)

func connect(h *hub, user string, room int) (*client, *bool) {
	stopped := false
	c := &client{send: make(chan []byte, room), cancel: func() { stopped = true }, subs: map[string][]string{}}
	if h.conns[user] == nil {
		h.conns[user] = map[*client]struct{}{}
	}
	h.conns[user][c] = struct{}{}
	return c, &stopped
}

func sent(c *client) string {
	var out []string
	for len(c.send) > 0 {
		out = append(out, string(<-c.send))
	}
	return strings.Join(out, "\n")
}

// What a page may ask to be told about.
func TestSubscribeMessages(t *testing.T) {
	h := newHub()
	c, _ := connect(h, "u", 9)
	for _, tc := range []struct {
		name, msg string
		ours      bool
		shows     string // records shown after it, by key
	}{
		{"broken JSON is not ours", `{"type":`, false, ""},
		{"another message is passed on", `{"type":"typing","pane":"a"}`, false, ""},
		{"a pane without a name", `{"type":"subscribe","rows":[{"table":"party","row":"1"}]}`, true, ""},
		{"a name too long", `{"type":"subscribe","pane":"` + strings.Repeat("p", 101) + `","rows":[{"table":"party","row":"1"}]}`, true, ""},
		{"rows without a table or ID are left out", `{"type":"subscribe","pane":"a","rows":[{"table":"party","row":"1"},{"row":"2"},{"table":"party"},{"table":"` + strings.Repeat("t", 41) + `","row":"3"}]}`, true, "party/1"},
		{"a second pane keeps the first", `{"type":"subscribe","pane":"b","rows":[{"table":"hearing","row":"h/1"}]}`, true, "party/1 hearing/h/1"},
		{"a pane's new rows take the place of the old", `{"type":"subscribe","pane":"a","rows":[{"table":"party","row":"2"}]}`, true, "party/2 hearing/h/1"},
		{"no rows end it", `{"type":"subscribe","pane":"a","rows":[]}`, true, "hearing/h/1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := h.subscribe(c, []byte(tc.msg)); got != tc.ours {
				t.Errorf("%v", got)
			}
			for _, key := range []string{"party/1", "party/2", "hearing/h/1"} {
				if got := c.shows(key); got != strings.Contains(tc.shows, key) {
					t.Errorf("%s: %v", key, got)
				}
			}
		})
	}
	t.Run("no more than 500 records on one connection", func(t *testing.T) {
		rows := make([]string, 600)
		for i := range rows {
			rows[i] = fmt.Sprintf(`{"table":"party","row":"n%d"}`, i)
		}
		h.subscribe(c, []byte(`{"type":"subscribe","pane":"big","rows":[`+strings.Join(rows, ",")+`]}`))
		if n := len(c.subs["big"]) + len(c.subs["b"]); n != MaxSubscriptions || !c.shows("party/n0") || c.shows("party/n599") {
			t.Errorf("%d", n)
		}
		h.subscribe(c, []byte(`{"type":"subscribe","pane":"more","rows":[{"table":"party","row":"late"}]}`))
		if c.shows("party/late") {
			t.Error("over the limit")
		}
	})
}

func TestPushedMessages(t *testing.T) {
	h := newHub()
	a, _ := connect(h, "a", 9)
	b, _ := connect(h, "b", 9)
	a.subs["p"] = []string{"task/t1", "hearing/x/y", "party/p1"}
	t.Run("only to the person", func(t *testing.T) {
		h.push("a", map[string]string{"text": "<é>"})
		if got := sent(a); got != `{"text":"\u003cé\u003e"}` || sent(b) != "" {
			t.Errorf("%s", got)
		}
	})
	t.Run("what JSON cannot hold is not sent", func(t *testing.T) {
		if h.push("a", func() {}); sent(a) != "" {
			t.Error("sent")
		}
	})
	t.Run("a change, and the record for whoever shows it", func(t *testing.T) {
		h.pushChange("a", "hearing/x/y", "0/1A", []string{"/api/v1/calendars"})
		if got := sent(a); got != `{"paths":["/api/v1/calendars"],"type":"changed"}`+"\n"+`{"lsn":"0/1A","rows":[{"row":"x/y","table":"hearing"}],"type":"recordChanged"}` {
			t.Errorf("%s", got)
		}
		h.pushChange("b", "hearing/x/y", "", []string{"/x"})
		if got := sent(b); got != `{"paths":["/x"],"type":"changed"}` {
			t.Errorf("%s", got)
		}
	})
	for key, path := range map[string]string{"task/t1": "/api/v1/queues", "hearing/x/y": "/api/v1/hearing-week", "party/p1": "/api/v1/case-lists"} {
		t.Run("a record taken away: "+key, func(t *testing.T) {
			h.withdraw("a", key, "0/2")
			if got := sent(a); !strings.Contains(got, `"`+path+`"`) || !strings.Contains(got, "recordChanged") || !strings.Contains(got, `"lsn":"0/2"`) {
				t.Errorf("%s", got)
			}
		})
	}
	t.Run("nothing is said of a record not shown", func(t *testing.T) {
		h.withdraw("b", "party/p1", "")
		h.withdraw("a", "", "")
		if sent(a)+sent(b) != "" {
			t.Error("told")
		}
	})
	t.Run("a page that stops reading is let go", func(t *testing.T) {
		_, stopped := connect(h, "slow", 1)
		h.push("slow", 1)
		if !h.has("slow") || *stopped {
			t.Fatal("too soon")
		}
		h.push("slow", 2)
		if h.has("slow") || !*stopped || len(h.users()) != 2 {
			t.Error(h.users())
		}
	})
}

func TestWhatIsLeftBeforeClosing(t *testing.T) {
	out := map[string]any{
		"deadlines":      []map[string]any{{"status": "open", "ruleLabel": "Año 1 account", "due": "2027-03-01"}, {"status": "met"}},
		"hearings":       []map[string]any{{"status": "scheduled", "hearingType": "Review", "start": "2027-03-02T09:00:00-08:00"}, {"status": "held"}},
		"standingOrders": []map[string]any{{"open": true, "kind": "Warrant", "detail": "FTA", "from": "2027-01-01"}, {"open": true, "kind": "Protection order"}, {"open": false, "kind": "Bond"}},
		"pendingOrders":  pendingOrders([]map[string]any{{"entered": false, "title": "Order"}, {"entered": true, "title": "Old"}, {"title": "unknown"}}),
		"balanceDue":     ledger.Money{Amount: 5, Currency: "USD"},
	}
	want := "Deadline|Año 1 account|2027-03-01;Hearing|Review|2027-03-02;Warrant|FTA|2027-01-01;Task|Call back|;Order to enter|Order|;Balance due|0.05 USD|;"
	got := ""
	for _, r := range BeforeClosing(out, []string{"Call back"}) {
		got += fmt.Sprintf("%v|%v|%v;", r["kind"], r["what"], r["date"])
	}
	if got != want {
		t.Errorf("%s", got)
	}
	if left := BeforeClosing(map[string]any{"balanceDue": ledger.Money{Amount: -5, Currency: "USD"}}, nil); left == nil || len(left) != 0 {
		t.Errorf("%v", left)
	}
	c := map[string]any{"standingOrders": []map[string]any{{"id": "w", "open": true, "kind": "Warrant"}, {"id": "s", "open": true, "kind": "Protection order", "served": "2027-01-01"}, {"id": "u", "open": true, "kind": "Protection order"}}}
	attention(c, calendar.MustDate("2027-03-01"), time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	if w, u := c["warrants"].([]map[string]any), c["unservedOrders"].([]map[string]any); len(w) != 1 || len(u) != 1 || u[0]["id"] != "u" {
		t.Errorf("%v %v", w, u)
	}
}

func TestSmallRules(t *testing.T) {
	for _, tc := range []struct {
		name   string
		n      storedNote
		groups []string
		want   bool
	}{
		{"a note is for all", storedNote{Users: []string{"b"}}, nil, true},
		{"a flag for nobody by name", storedNote{Flag: true}, nil, true},
		{"a flag for another", storedNote{Flag: true, Users: []string{"b"}}, []string{"g"}, false},
		{"a flag for my group", storedNote{Flag: true, Users: []string{"b"}, Groups: []string{"g"}}, []string{"h", "g"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.n.notifies("a", tc.groups); got != tc.want {
				t.Errorf("%v", got)
			}
		})
	}
	row := map[string]any{"dueGroup": "Today"}
	pause{}.mark(row)
	if setAsideLast(row) != 0 || row["dueGroup"] != "Today" {
		t.Error(row)
	}
	pause{"2027-04-01", "Waiting"}.mark(row)
	if setAsideLast(row) != 1 || setAsideLast("x") != 0 || row["dueGroup"] != SetAside || row["pauseReason"] != "Waiting" {
		t.Error(row)
	}
	if !(deadlineList{ID: "week"}).includes("civil", "week") || (deadlineList{ID: "civil", Practice: "civil"}).includes("civil", "later") {
		t.Error("includes")
	}
	if n := TableNames(); len(n) != len(tableRules) || n[0] > n[1] {
		t.Error(n)
	}
}

func TestUserAdminLists(t *testing.T) {
	config := roles.Workspace()
	groups := []adminGroupRow{{ID: "g1", Name: "Day", Roles: []string{"clerk", "judge"}, MemberIDs: []string{"u1"}}, {ID: "g2", Name: "Empty"}}
	show := func(rs []record) string {
		out := ""
		for _, r := range rs {
			out += fmt.Sprintf("%v=%v ", r["label"], r["held"])
		}
		return out
	}
	t.Run("a manager is not offered the System Admin role", func(t *testing.T) {
		none := func(string) bool { return false }
		if got := show(roleOptions(config, access.Held{Names: []string{"account_manager"}}, none)); strings.Contains(got, "System Admin") || strings.Contains(got, "manager") || !strings.HasPrefix(got, "Clerk=false Court investigator=false") {
			t.Errorf("%s", got)
		}
		if got := show(roleOptions(config, access.Held{Names: []string{"system_admin"}}, none)); !strings.Contains(got, "System Admin=false") || !strings.HasSuffix(got, "Account manager=false Configuration manager=false ") {
			t.Errorf("%s", got)
		}
		if got := show(roleOptions(config, access.Held{}, func(id string) bool { return id == "system_admin" })); !strings.Contains(got, "System Admin=true") {
			t.Errorf("a role already held is hidden: %s", got)
		}
	})
	t.Run("groups name their roles", func(t *testing.T) {
		if got := show(groupOptions(config, groups, []string{"g2"})); got != "Day (Clerk, Judge)=false Empty=true " {
			t.Errorf("%s", got)
		}
	})
	t.Run("a closed account is listed only where it is held", func(t *testing.T) {
		users := []adminAccount{{ID: "1", Name: "Ana", Title: "Clerk", Status: "active"}, {ID: "2", Name: "Bo", Title: "Judge", Status: "disabled"}, {ID: "3", Name: "Cy", Title: "x", Status: "disabled"}}
		if got := show(userOptions(users, []string{"2"})); got != "Ana · Clerk=false Bo · Judge=true " {
			t.Errorf("%s", got)
		}
	})
	t.Run("where a role comes from", func(t *testing.T) {
		if got := fmt.Sprint(heldRoles(adminAccount{Role: "clerk", GroupIDs: []string{"g1"}}, groups)); got != "map[clerk:[Own role Day] judge:[Day]]" {
			t.Errorf("%s", got)
		}
	})
	t.Run("permissions in words", func(t *testing.T) {
		if got := show(permissionOptions([]string{"search_addresses"})); !strings.Contains(got, "=true ") || strings.Contains(got, "_") {
			t.Errorf("%s", got)
		}
	})
	t.Run("lists of groups", func(t *testing.T) {
		lists, members := groupLists(groups)
		if len(lists) != 4 || len(members["with-roles"]) != 1 || members["empty"][0].ID != "g2" || lists[0]["count"] != 2 {
			t.Errorf("%v", lists)
		}
	})
	t.Run("views in the order of the rail", func(t *testing.T) {
		all := orderedViews()
		if got := viewLabels([]string{all[2], "nowhere", all[0]}); got != viewLabel(all[0])+", "+viewLabel(all[2]) {
			t.Errorf("%s", got)
		}
	})
}
