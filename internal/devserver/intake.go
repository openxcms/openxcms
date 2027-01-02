package devserver

import (
	"fmt"
	"openxcms/ui/caselists"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"openxcms/internal/devdata"
	"openxcms/internal/forms"
)

// Processing a filing after intake: a clerk accepts it (opening its case, or
// docketing it in the existing case) or returns it to the filer; staff assign
// it; the case then takes docket entries and a hearing. The case type,
// practice area, and participants come from the packet (docs/forms.md).

// Limits on text the clerk types into a docket entry or a return reason.
const (
	maxDocketRunes = 2000
	maxReasonRunes = 1000
)

// sessionCase is a case opened by accepting a filing while the server runs.
type sessionCase struct {
	ID, Number, Caption, TypeLabel, Practice, Judge string
	Opened, Filed                                   time.Time
	Parties                                         []caseParty
	access                                          filingAccess
}

type caseParty struct{ Name, Role string }

// docketEntry is an entry added while the server runs, on a session case or
// a generated one. A restricted entry describes a confidential document: only
// those who may see the filing's restricted documents see it.
type docketEntry struct {
	Text       string
	Entered    time.Time
	restricted bool
	filer      string
}

func (e docketEntry) visibleTo(viewer string) bool {
	return !e.restricted || (filingAccess{confidential: true, filer: e.filer}).permits(viewer)
}

// sessionHearing is a hearing set on a case while the server runs.
type sessionHearing struct {
	ID, Type, Room, Officer, Status string
	Start                           time.Time
}

// caseSet holds the session's cases, docket entries, and hearings. It has its
// own lock because reads of notes check case access while holding Server.mu.
type caseSet struct {
	mu       sync.RWMutex
	byID     map[string]*sessionCase
	order    []*sessionCase // oldest first
	docket   map[string][]docketEntry
	hearings map[string][]sessionHearing
	seq      int
}

func newCaseSet() *caseSet {
	return &caseSet{byID: map[string]*sessionCase{}, docket: map[string][]docketEntry{}, hearings: map[string][]sessionHearing{}}
}

// get returns a session case that viewer may see.
func (cs *caseSet) get(id, viewer string) (*sessionCase, bool) {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	c, ok := cs.byID[id]
	return c, ok && c.access.permits(viewer)
}

// lookup returns a session case without checking access, for recorded values.
func (cs *caseSet) lookup(id string) (*sessionCase, bool) {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	c, ok := cs.byID[id]
	return c, ok
}

// visible lists the session cases viewer may see, newest first.
func (cs *caseSet) visible(viewer string) []*sessionCase {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	var out []*sessionCase
	for i := len(cs.order) - 1; i >= 0; i-- {
		if c := cs.order[i]; c.access.permits(viewer) {
			out = append(out, c)
		}
	}
	return out
}

func (cs *caseSet) addDocket(caseID string, e ...docketEntry) {
	cs.mu.Lock()
	cs.docket[caseID] = append(cs.docket[caseID], e...)
	cs.mu.Unlock()
}

// docketRows are the entries added to a case that viewer may see, numbered
// after the case's generated entries.
func (cs *caseSet) docketRows(caseID, viewer string, after int, asOf time.Time) []map[string]any {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	var out []map[string]any
	for i, e := range cs.docket[caseID] {
		if e.visibleTo(viewer) && !e.Entered.After(asOf) {
			out = append(out, map[string]any{"number": after + i + 1, "entered": e.Entered.Format(time.DateOnly), "text": e.Text})
		}
	}
	return out
}

func (cs *caseSet) hearingRows(caseID string, asOf time.Time) []map[string]any {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	out := []map[string]any{}
	for _, h := range cs.hearings[caseID] {
		out = append(out, map[string]any{"id": h.ID, "start": h.Start.Format(time.RFC3339), "hearingType": h.Type,
			"courtroom": h.Room, "officer": h.Officer, "statusLabel": h.Status})
	}
	return out
}

// hearing finds a hearing set in this session by its id, with its case.
func (cs *caseSet) hearing(id string) (string, sessionHearing, bool) {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	for caseID, hs := range cs.hearings {
		for _, h := range hs {
			if h.ID == id {
				return caseID, h, true
			}
		}
	}
	return "", sessionHearing{}, false
}

// sessionHearingDetail is a hearing set in this session, as the Hearings
// view's detail shows it, if viewer may see its case.
func (s *Server) sessionHearingDetail(id, viewer string) (map[string]any, bool) {
	caseID, h, ok := s.cases.hearing(id)
	if !ok || !s.caseVisible(viewer, caseID) {
		return nil, false
	}
	caption, number := "", ""
	var bench map[string]any
	if c, ok := s.cases.get(caseID, viewer); ok {
		caption, number = c.Caption, c.Number
	} else if c, ok := s.recordsFor(viewer).cases[caseID]; ok {
		caption, number = c.Caption, c.Number
		bench = benchCase(s.recordsFor(viewer), c)
		who, _ := s.userByID(viewer)
		if a := s.accessOf(who); a != nil {
			bench = a.role.Redact(s.cfg.Roles, "court_case", bench)
		}
	}
	return map[string]any{"case": bench, "caseId": caseID, "caseCaption": caption, "caseNumber": number, "hearingType": h.Type,
		"start": h.Start.Format(time.RFC3339), "statusLabel": h.Status, "courtroom": h.Room, "officer": h.Officer,
		"matters": []any{}}, true
}

// caseVisible reports whether viewer may see a case: a generated one in the
// viewer's records, or a session case. It does not take Server.mu.
func (s *Server) caseVisible(viewer, id string) bool {
	if _, ok := s.recordsFor(viewer).cases[id]; ok {
		return true
	}
	_, ok := s.cases.get(id, viewer)
	return ok
}

// generatedDocketLen is the highest docket number of a generated case.
func (s *Server) generatedDocketLen(id string) int {
	n := 0
	for _, d := range s.allRecords.cases[id].Docket {
		n = max(n, d.Number)
	}
	return n
}

// matches reports whether every query word prefixes a word of the text, as
// the generated search index does.
func matches(query string, text ...string) bool {
	split := func(s string) []string {
		return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 127)
		})
	}
	terms := split(query)
	if len(terms) == 0 {
		return false
	}
	var words []string
	for _, t := range text {
		words = append(words, split(t)...)
		words = append(words, strings.ToLower(strings.ReplaceAll(t, "-", "")))
	}
	for _, term := range terms {
		found := false
		for _, w := range words {
			if strings.HasPrefix(w, term) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// searchSessionCases finds session cases by number, caption, or party name.
func (s *Server) searchSessionCases(viewer, q string) []searchResult {
	var out []searchResult
	for _, c := range s.cases.visible(viewer) {
		text := []string{c.Number, c.Caption}
		for _, p := range c.Parties {
			text = append(text, p.Name)
		}
		if matches(q, text...) {
			out = append(out, searchResult{Kind: "case", ID: c.ID, KindLabel: "Case", Title: c.Number + " · " + c.Caption,
				Subtitle: c.TypeLabel + " · opened " + c.Opened.Format(time.DateOnly), Icon: "folder", CaseID: c.ID})
		}
	}
	return out
}

// asCase is the session case in the shape the case lists filter.
func (c *sessionCase) asCase() devdata.Case {
	return devdata.Case{ID: c.ID, Number: c.Number, Caption: c.Caption, Practice: c.Practice, Opened: c.Opened,
		State: "Open", Judge: c.Judge, County: intakeCounty, Confidential: c.access.confidential}
}

// sessionCaseDetail is a session case's detail, as of t.
func (s *Server) sessionCaseDetail(c *sessionCase, viewer string, t time.Time) map[string]any {
	parties := []map[string]any{}
	for _, p := range c.Parties {
		parties = append(parties, map[string]any{"name": p.Name, "role": p.Role, "cases": 1})
	}
	docket := s.cases.docketRows(c.ID, viewer, 0, t)
	if docket == nil {
		docket = []map[string]any{}
	}
	return map[string]any{
		"caption": c.Caption, "caseNumber": c.Number, "caseType": c.TypeLabel, "definitionVersion": 1,
		"stateLabel": "Open", "opened": c.Opened.Format(time.DateOnly), "judge": c.Judge,
		"filed": c.Filed.Format(time.DateOnly), "county": intakeCounty,
		"confidential": c.access.confidential, "parties": parties, "docket": docket, "hearings": s.cases.hearingRows(c.ID, t),
	}
}

// filingFor returns the filing behind a work queue task that actor may act
// on, or a rejection reason. A preview task has no filing and no reason.
func (s *Server) filingFor(actor user, cmd command, verb string) (*filing, string) {
	id := cmd.Target["list"]
	fl, ok := s.filingByTask[id]
	if !ok {
		if _, preview := s.tasks.get(id, actor.UserID); preview {
			return nil, "" // the preview data's tasks have no filing: no effect
		}
		return nil, "Choose a filing in a work queue to " + verb + "."
	}
	if !fl.access.permits(actor.UserID) {
		return nil, "Choose a filing in a work queue to " + verb + "."
	}
	if !fl.canIssue(actor.UserID) {
		return nil, "You do not have access to all documents in this filing."
	}
	if fl.State != "" {
		return nil, "This filing was already " + fl.State + "."
	}
	return fl, ""
}

// acceptFiling accepts a filing: it issues any court documents not yet
// issued, then opens the packet's case, or dockets the filing in the case it
// names. Every step succeeds or nothing changes. It returns a rejection
// reason, or "" with the case ID.
func (s *Server) acceptFiling(actor user, cmd command) (caseID, reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fl, reason := s.filingFor(actor, cmd, "accept")
	if fl == nil {
		return "", reason
	}
	if fl.Review != "" && fl.Review != "recommended" {
		return "", "An examiner must recommend approval before this filing is accepted."
	}
	if fl.Packet.ExistingCase && !s.caseVisible(actor.UserID, fl.CaseID) {
		return "", fmt.Sprintf("Case %s is not open yet. Accept the filing that opens it first.", fl.CaseNumber)
	}
	if files := fl.Packet.Files; files != nil && len(files.MatchOpening) > 0 {
		matched := false
		for _, original := range s.filings {
			if original.CaseID == fl.CaseID && original.State == "accepted" && !original.Packet.ExistingCase {
				matched = files.Matches(s.cfg.Forms.SharedValues(original.Sub), s.cfg.Forms.SharedValues(fl.Sub))
				break
			}
		}
		if !matched {
			return "", "The filing does not match the opening documents. Check the case number and the answers."
		}
	}
	if !fl.Issued {
		if reason := s.issueLocked(actor, fl, cmd.txID); reason != "" {
			return "", reason
		}
	}
	now := s.cfg.Now()
	entries := []docketEntry{}
	if !fl.Packet.ExistingCase {
		opening, title, err := s.cfg.Forms.Opening(fl.Packet, fl.Sub)
		if err != nil {
			return "", err.Error()
		}
		c := &sessionCase{ID: fl.CaseID, Number: fl.CaseNumber, Caption: fl.Caption, TypeLabel: title,
			Practice: fl.Packet.Practice, Judge: fl.PresidingJudge, Opened: now, Filed: fl.Received.In(devdata.CourtZone), access: fl.access}
		if c.Judge == "" {
			c.Judge = judgeName
		}
		// Name the parties from the public forms, unless the case itself is restricted.
		values := s.cfg.Forms.SharedValues(fl.publicSubmission(s.cfg.Forms))
		if fl.access.confidential {
			values = s.cfg.Forms.SharedValues(fl.Sub)
		}
		for _, p := range fl.Packet.Parties {
			if name := strings.TrimSpace(values[p.Name]); name != "" {
				role := p.Role
				if opening != nil && opening.Select != nil {
					for _, pp := range opening.Participants {
						if pp.Name == p.Name && !slices.ContainsFunc(fl.Packet.Opens.Participants, func(base forms.OpensParticipant) bool { return base.ID == pp.ID && base.Role == pp.Role }) {
							role = strings.ToUpper(pp.Role[:1]) + strings.ReplaceAll(pp.Role[1:], "_", " ")
							break
						}
					}
				}
				c.Parties = append(c.Parties, caseParty{Name: name, Role: role})
			}
		}
		s.cases.mu.Lock()
		s.cases.byID[c.ID] = c
		s.cases.order = append(s.cases.order, c)
		s.cases.mu.Unlock()
		entries = append(entries, docketEntry{Text: fmt.Sprintf("Case opened: %s accepted filing %s.", actor.DisplayName, fl.Receipt), Entered: now})
	}
	for i, item := range fl.Items {
		text := fmt.Sprintf("%s, filed by %s (filing %s).", item.Title, fl.Filer, fl.Receipt)
		switch item.Kind {
		case "attachment":
			text = fmt.Sprintf("Attachment: %s, filed by %s (filing %s).", item.Title, fl.Filer, fl.Receipt)
		case "issued":
			text = fmt.Sprintf("%s: %s.", item.Review, item.Title)
		}
		entries = append(entries, docketEntry{Text: text, Entered: now, restricted: item.Confidential, filer: fl.By})
		if i == len(fl.Sub.Forms)+len(fl.Sub.Attachments)-1 && fl.Review == "recommended" { // after the last filed item
			entries = append(entries, docketEntry{Text: fmt.Sprintf("Examiner's review: %s recommended approval. %s", fl.Reviewer, fl.Findings), Entered: now})
		}
	}
	s.cases.addDocket(fl.CaseID, entries...)
	fl.State = "accepted"
	what := "opened case"
	if fl.Packet.ExistingCase {
		what = "docketed it in case"
	}
	fl.History = append(fl.History, historyEntry{At: now, Text: fmt.Sprintf("%s accepted the filing and %s %s.", actor.DisplayName, what, fl.CaseNumber)})
	return fl.CaseID, ""
}

// publicSubmission is the submission without its confidential forms.
func (fl *filing) publicSubmission(lib *forms.Library) forms.Submission {
	sub := fl.Sub
	sub.Forms = nil
	for _, fv := range fl.Sub.Forms {
		if !lib.Forms[fv.Code].Confidential {
			sub.Forms = append(sub.Forms, fv)
		}
	}
	return sub
}

// returnFiling returns a filing to its filer with the clerk's reason, and
// tells the filer. It returns a rejection reason, or "".
func (s *Server) returnFiling(actor user, cmd command) string {
	reason, _ := cmd.Input["reason"].(string)
	reason = strings.TrimSpace(reason)
	switch {
	case reason == "":
		return "Give the filer a reason for returning the filing."
	case utf8.RuneCountInString(reason) > maxReasonRunes:
		return fmt.Sprintf("The reason is limited to %d characters.", maxReasonRunes)
	}
	s.mu.Lock()
	fl, why := s.filingFor(actor, cmd, "return")
	if fl == nil {
		s.mu.Unlock()
		return why
	}
	now := s.cfg.Now()
	fl.State, fl.ReturnReason = "returned", reason
	fl.History = append(fl.History, historyEntry{At: now, Text: fmt.Sprintf("%s returned the filing to the filer: %s", actor.DisplayName, reason)})
	filer, receipt := fl.By, fl.Receipt
	s.mu.Unlock()
	if filer != actor.UserID {
		s.push(filer, map[string]any{"type": "notice", "text": fmt.Sprintf("The court returned your filing %s: %s", receipt, reason)})
	}
	return ""
}

// assignFiling assigns a filing to the user who asks. It returns a rejection
// reason, or "".
func (s *Server) assignFiling(actor user, cmd command) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	fl, reason := s.filingFor(actor, cmd, "assign")
	if fl == nil || fl.Assignee == actor.DisplayName {
		return reason
	}
	fl.Assignee = actor.DisplayName
	fl.History = append(fl.History, historyEntry{At: s.cfg.Now(), Text: "Assigned to " + actor.DisplayName + "."})
	return ""
}

// addDocketEntry adds the clerk's entry to a case's docket. It returns a
// rejection reason, or "" with the case ID.
func (s *Server) addDocketEntry(actor user, cmd command) (string, string) {
	text, _ := cmd.Input["text"].(string)
	text = strings.TrimSpace(text)
	id := cmd.Target["list"]
	switch {
	case !s.caseVisible(actor.UserID, id):
		return "", "Choose a case to add a docket entry to."
	case text == "":
		return "", "The docket entry is empty."
	case utf8.RuneCountInString(text) > maxDocketRunes:
		return "", fmt.Sprintf("Docket entries are limited to %d characters.", maxDocketRunes)
	}
	s.cases.addDocket(id, docketEntry{Text: text, Entered: s.cfg.Now()})
	return id, ""
}

// setHearing sets a hearing on a case: at the setting named in the case's
// issued citation, or three weeks out. A case has one scheduled hearing at a
// time. Preview hearings and calendars are accepted without effect. It
// returns a rejection reason, or "" with the case ID.
func (s *Server) setHearing(actor user, cmd command) (string, string) {
	id := cmd.Target["list"]
	now := s.cfg.Now()
	start := courtDayAfter(now, 21)
	start = time.Date(start.Year(), start.Month(), start.Day(), 9, 0, 0, 0, start.Location())
	kind := "Hearing"
	s.mu.Lock()
	if fl, isFiling := s.filingByTask[id]; isFiling {
		if !fl.access.permits(actor.UserID) {
			s.mu.Unlock()
			return "", "Choose a case to set a hearing in."
		}
		if _, open := s.cases.get(fl.CaseID, actor.UserID); !open {
			s.mu.Unlock()
			return "", "Accept the filing to open its case before setting a hearing."
		}
		id = fl.CaseID
	}
	for _, fl := range s.filings {
		if fl.CaseID == id && !fl.Packet.ExistingCase && !fl.Hearing.IsZero() {
			start, kind = fl.Hearing, "Hearing on the petition"
		}
	}
	s.mu.Unlock()
	if !s.caseVisible(actor.UserID, id) {
		if _, preview := s.hearings[id]; preview {
			return "", ""
		}
		return "", "Choose a case to set a hearing in."
	}
	s.cases.mu.Lock()
	defer s.cases.mu.Unlock()
	for _, h := range s.cases.hearings[id] {
		if h.Status == "Scheduled" {
			return "", "This case already has a hearing set for " + h.Start.Format("January 2, 2006") + "."
		}
	}
	s.cases.seq++
	list := append(s.cases.hearings[id], sessionHearing{ID: fmt.Sprintf("sh-%d", s.cases.seq), Type: kind,
		Room: hearingRoom, Officer: judgeName, Status: "Scheduled", Start: start})
	sort.Slice(list, func(a, b int) bool { return list[a].Start.Before(list[b].Start) })
	s.cases.hearings[id] = list
	return id, ""
}

// pushCaseChange tells everyone who may see a case that it changed, and the
// case lists that hold it, and any other paths given.
func (s *Server) pushCaseChange(caseID string, lists bool, more ...string) {
	paths := append([]string{"/api/v1/cases/" + caseID}, more...)
	if lists {
		paths = append(paths, "/api/v1/case-lists", "/api/v1/case-lists/recent/cases", "/api/v1/case-lists/confidential/cases")
		for _, l := range caselists.Lists {
			if l.Group == "Practice areas" {
				paths = append(paths, "/api/v1/case-lists/"+l.ID+"/cases")
			}
		}
	}
	for _, u := range s.users {
		if s.caseVisible(u.UserID, caseID) {
			s.push(u.UserID, map[string]any{"type": "changed", "paths": paths})
		}
	}
}

// reviewFiling records an examiner's review of a filing that needs one:
// approval recommended with findings, or questions sent to the filer. It
// returns a rejection reason, or "".
func (s *Server) reviewFiling(actor user, cmd command, recommend bool) string {
	text, _ := cmd.Input["text"].(string)
	text = strings.TrimSpace(text)
	switch {
	case text == "" && recommend:
		return "Record what you found."
	case text == "":
		return "Write the questions for the filer."
	case utf8.RuneCountInString(text) > maxReasonRunes:
		return fmt.Sprintf("The review is limited to %d characters.", maxReasonRunes)
	}
	s.mu.Lock()
	fl, reason := s.filingFor(actor, cmd, "review")
	if fl == nil {
		s.mu.Unlock()
		if reason == "" {
			return "Only filings from the court forms page can be reviewed here."
		}
		return reason
	}
	if fl.Review == "" || fl.Review == "recommended" {
		s.mu.Unlock()
		return "This filing does not need a review now."
	}
	now := s.cfg.Now()
	if recommend {
		fl.Review, fl.Reviewer, fl.Findings = "recommended", actor.DisplayName, text
		fl.History = append(fl.History, historyEntry{At: now, Text: fmt.Sprintf("%s recommended approval: %s", actor.DisplayName, text)})
		s.mu.Unlock()
		return ""
	}
	fl.Review = "questioned"
	fl.History = append(fl.History, historyEntry{At: now, Text: fmt.Sprintf("%s asked the filer: %s", actor.DisplayName, text)})
	filer, receipt := fl.By, fl.Receipt
	s.mu.Unlock()
	if filer != actor.UserID {
		s.push(filer, map[string]any{"type": "notice", "text": fmt.Sprintf("The court has questions about your filing %s: %s", receipt, text)})
	}
	return ""
}

// assignJudge simulates the clerk commands for filings and cases opened in this session.
func (s *Server) assignJudge(actor user, cmd command) string {
	id, _ := cmd.Input["judgeId"].(string)
	judge, ok := s.userByID(id)
	if !ok || !slices.Contains(s.roleNames(judge), "judge") {
		return "Choose an active judicial officer."
	}
	if !slices.Contains(s.roleNames(actor), "clerk") {
		return "Only a clerk may assign the presiding judge."
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if cmd.Type == "filing.assignJudge" {
		fl, why := s.filingFor(actor, cmd, "assign a judge to")
		if why != "" {
			return why
		}
		if fl == nil || fl.Packet.Opens == nil || fl.Issued {
			return "Choose an opening filing before issuing its documents."
		}
		fl.PresidingJudge = judge.DisplayName
		fl.History = append(fl.History, historyEntry{At: s.cfg.Now(), Text: "Presiding judge: " + judge.DisplayName})
		return ""
	}
	s.cases.mu.Lock()
	defer s.cases.mu.Unlock()
	c := s.cases.byID[cmd.Target["list"]]
	if c == nil || !c.access.permits(actor.UserID) {
		return "Choose a case opened from a filing."
	}
	// Readers may still hold the old session snapshot.
	updated := *c
	updated.Judge = judge.DisplayName
	s.cases.byID[c.ID] = &updated
	for i, v := range s.cases.order {
		if v.ID == c.ID {
			s.cases.order[i] = &updated
			break
		}
	}
	return ""
}
func (s *Server) judgeChoices(viewer string) []map[string]string {
	actor, ok := s.userByID(viewer)
	if !ok || !slices.Contains(s.roleNames(actor), "clerk") {
		return nil
	}
	var judges []map[string]string
	for _, u := range s.users {
		if slices.Contains(s.roleNames(u), "judge") {
			judges = append(judges, map[string]string{"id": u.UserID, "name": u.DisplayName})
		}
	}
	return judges
}
