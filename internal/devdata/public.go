package devdata

import (
	"sort"
	"strings"
	"time"
)

// PublicPolicy says what the court publishes on the public portal
// (docs/sealing-and-public-access.md#public-view). Records are confidential
// by default: only the practice areas listed here are public, and within
// them a case marked confidential never is.
type PublicPolicy struct {
	// Practices are the practice areas whose nonconfidential cases are public.
	Practices []string
	// ProtectiveOrderStatus publishes each protective order's number, kind,
	// status, dates, and county: never its parties, its case, or the case's
	// number, which could reveal a protected person's identity or location.
	ProtectiveOrderStatus bool
}

// DefaultPublicPolicy is the fictional pilot court's policy: family,
// guardianship, and juvenile records stay confidential.
var DefaultPublicPolicy = PublicPolicy{Practices: []string{"criminal", "civil", "probate"}, ProtectiveOrderStatus: true}

// The public projection holds only what the policy discloses. It is built
// once from committed data; the public read path never reads anything else.
type (
	PublicCase struct {
		ID       string              `json:"id"`
		Number   string              `json:"number"`
		Caption  string              `json:"caption"`
		Type     string              `json:"type"`
		Status   string              `json:"status"`
		Filed    string              `json:"filed"` // local date
		County   string              `json:"county"`
		Judge    string              `json:"judge"`
		Parties  []PublicParticipant `json:"parties"`
		Hearings []PublicHearing     `json:"hearings"`
		Docket   []PublicDocketEntry `json:"docket"`
		filed    time.Time
	}
	PublicParticipant struct {
		PartyID string `json:"partyId"`
		Name    string `json:"name"`
		Role    string `json:"role"`
	}
	PublicDocketEntry struct {
		Number int    `json:"number"`
		Date   string `json:"date"`
		Text   string `json:"text"`
	}
	PublicParty struct {
		ID    string            `json:"id"`
		Name  string            `json:"name"`
		Cases []PublicPartyCase `json:"cases"`
	}
	PublicPartyCase struct {
		CaseID  string `json:"caseId"`
		Number  string `json:"number"`
		Caption string `json:"caption"`
		Role    string `json:"role"`
		Status  string `json:"status"`
		Filed   string `json:"filed"`
		County  string `json:"county"`
	}
	PublicHearing struct {
		ID          string `json:"id"`
		CaseID      string `json:"caseId"`
		CaseNumber  string `json:"caseNumber"`
		CaseCaption string `json:"caseCaption"`
		Type        string `json:"type"`
		Start       string `json:"start"` // RFC 3339, in the court's time zone
		Courtroom   string `json:"courtroom"`
		Judge       string `json:"judge"`
		Status      string `json:"status"`
		County      string `json:"county"`
	}
	PublicOrder struct {
		Number  string `json:"number"`
		Type    string `json:"type"`
		Status  string `json:"status"`
		Issued  string `json:"issued"`
		Expires string `json:"expires"`
		County  string `json:"county"`
		issued  time.Time
	}
)

// PublicHit is one public search result. Kind is case, party, hearing, or po.
type PublicHit struct {
	Kind       string `json:"kind"`
	ID         string `json:"id"`
	Title      string `json:"title"`
	CaseNumber string `json:"caseNumber,omitempty"`
	Caption    string `json:"caption,omitempty"` // a hearing's case
	Type       string `json:"type,omitempty"`    // case type or order type
	Status     string `json:"status,omitempty"`  // of the case, hearing, or order
	Date       string `json:"date,omitempty"`    // filed, hearing start, or order issued
	County     string `json:"county,omitempty"`
	Role       string `json:"role,omitempty"` // a party's role in their latest public case
	More       int    `json:"more,omitempty"` // a party's other public cases
	rank       int
	at         int64
}

// Public is the public projection and its search index.
type Public struct {
	Cases    []*PublicCase // newest first
	Parties  map[string]*PublicParty
	Hearings map[string]*PublicHearing
	Orders   map[string]*PublicOrder // by number
	cases    map[string]*PublicCase
	entries  []pubEntry
}

type pubEntry struct {
	kind   string
	id     string
	tokens []string
	at     time.Time // filed, hearing start, or issued
}

const dateOnly = "2006-01-02"

// Public builds the public projection under a policy.
func (d *Data) Public(policy PublicPolicy) *Public {
	pub := &Public{Parties: map[string]*PublicParty{}, Hearings: map[string]*PublicHearing{}, Orders: map[string]*PublicOrder{}, cases: map[string]*PublicCase{}}
	practices := map[string]bool{}
	for _, p := range policy.Practices {
		practices[p] = true
	}
	parties := map[string]Party{}
	for _, p := range d.Parties {
		parties[p.ID] = p
	}
	for _, c := range d.Cases {
		if c.Confidential || !practices[c.Practice] {
			continue
		}
		filed := localDate(c.Opened)
		pc := &PublicCase{ID: c.ID, Number: c.Number, Caption: c.Caption, Type: c.TypeLabel, Status: c.State,
			Filed: filed.Format(dateOnly), County: c.County, Judge: c.Judge, filed: filed,
			Parties: []PublicParticipant{}, Hearings: []PublicHearing{}, Docket: []PublicDocketEntry{}}
		for _, pt := range c.Parties {
			p := parties[pt.PartyID]
			pc.Parties = append(pc.Parties, PublicParticipant{PartyID: p.ID, Name: p.Name(), Role: pt.Role})
			pp := pub.Parties[p.ID]
			if pp == nil {
				pp = &PublicParty{ID: p.ID, Name: p.Name()}
				pub.Parties[p.ID] = pp
			}
			pp.Cases = append(pp.Cases, PublicPartyCase{CaseID: c.ID, Number: c.Number, Caption: c.Caption, Role: pt.Role,
				Status: c.State, Filed: pc.Filed, County: c.County})
		}
		for _, e := range c.Docket {
			pc.Docket = append(pc.Docket, PublicDocketEntry{Number: e.Number, Date: localDate(e.Entered).Format(dateOnly), Text: e.Text})
		}
		for _, hi := range d.HearingsOf(c.ID) {
			h := d.Hearings[hi]
			ph := PublicHearing{ID: h.ID, CaseID: c.ID, CaseNumber: c.Number, CaseCaption: c.Caption, Type: h.Type,
				Start: h.Start.Format(time.RFC3339), Courtroom: h.Courtroom, Judge: h.Judge, Status: h.Status, County: c.County}
			pc.Hearings = append(pc.Hearings, ph)
			pub.Hearings[h.ID] = &ph
			num := strings.ToLower(c.Number)
			pub.entries = append(pub.entries, pubEntry{"hearing", h.ID,
				append(append(words(h.Type), words(c.Caption)...), num, strings.ReplaceAll(num, "-", ""), h.Start.Format(dateOnly)), h.Start})
		}
		pub.Cases = append(pub.Cases, pc)
		pub.cases[c.ID] = pc
		num := strings.ToLower(c.Number)
		pub.entries = append(pub.entries, pubEntry{"case", c.ID, append(words(c.Caption), num, strings.ReplaceAll(num, "-", "")), filed})
	}
	for _, p := range pub.Parties {
		pub.entries = append(pub.entries, pubEntry{"party", p.ID, words(p.Name), pub.cases[p.Cases[0].CaseID].filed})
	}
	if policy.ProtectiveOrderStatus {
		county := map[string]string{}
		for _, c := range d.Cases {
			county[c.ID] = c.County
		}
		for _, o := range d.ProtectiveOrders {
			po := &PublicOrder{Number: o.Number, Type: o.Type, Status: o.Status, Issued: o.Issued.Format(dateOnly),
				Expires: o.Expires.Format(dateOnly), County: county[o.CaseID], issued: o.Issued}
			pub.Orders[o.Number] = po
			num := strings.ToLower(o.Number)
			pub.entries = append(pub.entries, pubEntry{"po", o.Number, []string{num, strings.ReplaceAll(num, "-", "")}, o.Issued})
		}
	}
	// A stable order for ties: entries were added from maps.
	sort.SliceStable(pub.entries, func(i, j int) bool {
		if !pub.entries[i].at.Equal(pub.entries[j].at) {
			return pub.entries[i].at.After(pub.entries[j].at)
		}
		return pub.entries[i].id < pub.entries[j].id
	})
	return pub
}

// Case returns a public case.
func (p *Public) Case(id string) (*PublicCase, bool) { c, ok := p.cases[id]; return c, ok }

// Search answers the portal's search box: every query word must prefix a
// word of the result. Case and order numbers rank first, then cases and
// parties, then hearings, newest first within a rank. It returns up to
// limit hits and the number of matches.
func (p *Public) Search(q string, limit int) ([]PublicHit, int) {
	terms := words(q)
	if len(terms) == 0 {
		return []PublicHit{}, 0
	}
	return p.collect(limit, func(e pubEntry) (int, bool) {
		rank, ok := match(terms, e.tokens)
		if e.kind == "hearing" {
			rank += 3
		}
		return rank, ok
	})
}

// AdvancedQuery is an advanced search: one kind of record, optional text,
// a filing-date range, and a county. For hearings and parties, the dates and
// county are those of the case; for protective orders, the issue date.
type AdvancedQuery struct {
	Kind     string // case, party, hearing, or po
	Text     string
	From, To time.Time // inclusive local dates; zero for open
	County   string
}

// Advanced answers an advanced search, newest first.
func (p *Public) Advanced(q AdvancedQuery, limit int) ([]PublicHit, int) {
	terms := words(q.Text)
	inRange := func(t time.Time) bool {
		d := localDate(t)
		return (q.From.IsZero() || !d.Before(localDate(q.From))) && (q.To.IsZero() || !d.After(localDate(q.To)))
	}
	caseOK := func(c *PublicCase) bool {
		return c != nil && inRange(c.filed) && (q.County == "" || c.County == q.County)
	}
	return p.collect(limit, func(e pubEntry) (int, bool) {
		if e.kind != q.Kind {
			return 0, false
		}
		if len(terms) > 0 {
			if _, ok := match(terms, e.tokens); !ok {
				return 0, false
			}
		}
		switch e.kind {
		case "case":
			return 0, caseOK(p.cases[e.id])
		case "hearing":
			return 0, caseOK(p.cases[p.Hearings[e.id].CaseID])
		case "party":
			for _, pc := range p.Parties[e.id].Cases {
				if caseOK(p.cases[pc.CaseID]) {
					return 0, true
				}
			}
			return 0, false
		case "po":
			o := p.Orders[e.id]
			return 0, inRange(o.issued) && (q.County == "" || o.County == q.County)
		}
		return 0, false
	})
}

func (p *Public) collect(limit int, keep func(pubEntry) (int, bool)) ([]PublicHit, int) {
	hits := []PublicHit{}
	for _, e := range p.entries {
		rank, ok := keep(e)
		if !ok {
			continue
		}
		h := p.hit(e)
		h.rank = rank
		hits = append(hits, h)
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].rank < hits[j].rank })
	total := len(hits)
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, total
}

func (p *Public) hit(e pubEntry) PublicHit {
	switch e.kind {
	case "case":
		c := p.cases[e.id]
		return PublicHit{Kind: "case", ID: c.ID, Title: c.Caption, CaseNumber: c.Number, Type: c.Type, Status: c.Status, Date: c.Filed, County: c.County}
	case "party":
		pp := p.Parties[e.id]
		latest := pp.Cases[0]
		return PublicHit{Kind: "party", ID: pp.ID, Title: pp.Name, CaseNumber: latest.Number, Role: latest.Role, Date: latest.Filed, County: latest.County, More: len(pp.Cases) - 1}
	case "hearing":
		h := p.Hearings[e.id]
		return PublicHit{Kind: "hearing", ID: h.ID, Title: h.Type, CaseNumber: h.CaseNumber, Caption: h.CaseCaption, Status: h.Status, Date: h.Start, County: h.County}
	default:
		o := p.Orders[e.id]
		return PublicHit{Kind: "po", ID: o.Number, Title: o.Number, Type: o.Type, Status: o.Status, Date: o.Issued, County: o.County}
	}
}
