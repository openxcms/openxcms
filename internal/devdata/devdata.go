// Package devdata generates fictional cases and parties for development.
// The output is deterministic for a given seed, so tests and screenshots are
// repeatable. Every name is a random combination of common first and last
// names; none is meant to identify a real person.
package devdata

import (
	"fmt"
	"math/rand/v2"
	"sort"
	"time"
)

// Party is a person in one or more cases.
type Party struct {
	ID        string
	GivenName string
	Family    string
	BirthYear int
}

// Name is the party's full name.
func (p Party) Name() string { return p.GivenName + " " + p.Family }

// Participation is one party's role in one case.
type Participation struct {
	PartyID string
	Role    string
}

// DocketEntry is one entry in a case's register of actions.
type DocketEntry struct {
	Number  int
	Entered time.Time
	Text    string
}

// Case is one generated case.
type Case struct {
	ID           string
	Number       string
	Practice     string // criminal, civil, family, probate, guardianship_conservatorship
	TypeLabel    string
	Caption      string
	State        string
	Opened       time.Time
	Judge        string
	County       string // of Riverside State, where the case is filed
	Confidential bool
	Parties      []Participation
	Docket       []DocketEntry
}

// Data is a generated set of cases and parties.
type Data struct {
	Cases   []Case
	Parties []Party
	// Hearings and ProtectiveOrders are the cases' calendar and orders.
	Hearings         []Hearing
	ProtectiveOrders []ProtectiveOrder
	byParty          map[string][]int // party ID → indexes into Cases
	hearingsOf       map[string][]int // case ID → indexes into Hearings
}

// CasesOf returns the indexes of the cases a party appears in, newest first.
func (d *Data) CasesOf(partyID string) []int { return d.byParty[partyID] }

// WithoutConfidential returns a view whose party histories and counts contain
// only nonconfidential cases, preserving the original opening-date order.
func (d *Data) WithoutConfidential() *Data {
	visible := &Data{byParty: map[string][]int{}}
	for _, c := range d.Cases {
		if c.Confidential {
			continue
		}
		i := len(visible.Cases)
		visible.Cases = append(visible.Cases, c)
		for _, p := range c.Parties {
			visible.byParty[p.PartyID] = append(visible.byParty[p.PartyID], i)
		}
	}
	for _, p := range d.Parties {
		if len(visible.CasesOf(p.ID)) > 0 {
			visible.Parties = append(visible.Parties, p)
		}
	}
	return visible
}

type practice struct {
	key, prefix, label string
	weight             int
	roles              []string
	states             []string
	caption            func(ps []Party) string
	docket             []string
}

var practices = []practice{
	{"criminal", "CR", "Felony", 30, []string{"Defendant"}, []string{"Pre-arraignment", "Pending trial", "Sentenced", "Dismissed"},
		func(ps []Party) string { return "State v. " + ps[0].Name() },
		[]string{"Complaint filed.", "Arraignment held. Plea of not guilty entered.", "Bail set.", "Discovery order entered.", "Pretrial conference held.", "Plea agreement filed.", "Sentencing hearing held."}},
	{"civil", "CV", "Civil (unlimited)", 25, []string{"Plaintiff", "Defendant"}, []string{"Pending service", "At issue", "Judgment entered", "Dismissed"},
		func(ps []Party) string { return ps[0].Family + " v. " + ps[1].Family },
		[]string{"Complaint filed.", "Summons issued.", "Proof of service filed.", "Answer filed.", "Case management conference held.", "Motion for summary judgment filed.", "Judgment entered."}},
	{"family", "FL", "Dissolution of marriage", 20, []string{"Petitioner", "Respondent", "Minor child"}, []string{"Pending", "Temporary orders", "Judgment entered"},
		func(ps []Party) string { return "In re Marriage of " + ps[0].Name() + " and " + ps[1].Name() },
		[]string{"Petition for dissolution filed.", "Response filed.", "Request for temporary orders filed.", "Temporary custody order entered.", "Mediation referral issued.", "Judgment of dissolution entered."}},
	{"probate", "PR", "Estate administration", 15, []string{"Decedent", "Petitioner", "Personal representative"}, []string{"Pending", "Letters issued", "Closed"},
		func(ps []Party) string { return "Estate of " + ps[0].Name() },
		[]string{"Petition for probate filed.", "Notice of petition published.", "Order for probate entered.", "Letters testamentary issued.", "Inventory and appraisal filed.", "Order of final distribution entered."}},
	{"guardianship_conservatorship", "GC", "Conservatorship of the estate", 10, []string{"Protected person", "Petitioner", "Conservator"}, []string{"Pending", "Under supervision", "Closed"},
		func(ps []Party) string { return "Conservatorship of " + ps[0].Name() },
		[]string{"Petition for appointment of conservator filed.", "Court investigator report filed.", "Order appointing conservator entered.", "Letters of conservatorship issued.", "Inventory and appraisal filed.", "First account and report filed."}},
}

var givenNames = []string{
	"Aaliyah", "Abdul", "Ada", "Adrian", "Aiko", "Alejandro", "Amara", "Amir", "Ana", "Andre", "Anika", "Arjun", "Ava", "Beatriz",
	"Benjamin", "Bianca", "Bilal", "Camila", "Carlos", "Chen", "Chloe", "Daniela", "Darius", "David", "Deepa", "Diego", "Dmitri",
	"Elena", "Eli", "Emeka", "Emily", "Esperanza", "Ethan", "Fatima", "Felix", "Grace", "Hana", "Hassan", "Hector", "Ines", "Isaac",
	"Isabel", "Jamal", "James", "Jasmine", "Javier", "Jin", "Joaquin", "Jordan", "Jose", "Kai", "Kamala", "Keisha", "Kenji", "Kwame",
	"Lakshmi", "Laura", "Leila", "Leon", "Liam", "Lucia", "Luis", "Maya", "Malik", "Marcus", "Maria", "Mateo", "Mei", "Miguel",
	"Mohammed", "Nadia", "Naomi", "Nikhil", "Noah", "Nora", "Olga", "Omar", "Owen", "Priya", "Rafael", "Rahul", "Rania", "Ravi",
	"Rebecca", "Ricardo", "Rosa", "Ruth", "Samuel", "Sara", "Sean", "Sofia", "Sun", "Tariq", "Teresa", "Thomas", "Tomas", "Valentina",
	"Victor", "Wei", "William", "Ximena", "Yara", "Yusuf", "Zainab", "Zoe",
}

var familyNames = []string{
	"Abara", "Achebe", "Adams", "Aguilar", "Ahmed", "Alvarez", "Andersen", "Bauer", "Bello", "Bennett", "Brooks", "Byrne", "Castillo",
	"Chandra", "Chen", "Coleman", "Costa", "Cruz", "Delgado", "Diaz", "Dubois", "Edwards", "Ellison", "Estrada", "Farah", "Fernandes",
	"Fischer", "Flores", "Foster", "Garcia", "Gill", "Gonzalez", "Gupta", "Haddad", "Hall", "Hansen", "Harris", "Hayes", "Hernandez",
	"Hoang", "Holm", "Hughes", "Ibrahim", "Ivanova", "Jackson", "Jensen", "Johnson", "Kaur", "Kim", "Kowalczyk", "Kumar", "Lambert",
	"Larsen", "Lee", "Lindqvist", "Lopez", "Mahmoud", "Martin", "Mendoza", "Meyer", "Mitchell", "Morales", "Moreno", "Mwangi",
	"Nakamura", "Nguyen", "Novak", "Nunez", "Obi", "Okafor", "Olsen", "Ortiz", "Osei", "Park", "Patel", "Perez", "Petrov", "Phillips",
	"Quinn", "Ramirez", "Reyes", "Rivera", "Robinson", "Rodriguez", "Romero", "Rossi", "Sanchez", "Santos", "Schmidt", "Shah",
	"Silva", "Singh", "Sokolov", "Suzuki", "Tan", "Taylor", "Torres", "Tran", "Turner", "Vargas", "Vartanian", "Vasquez", "Walker",
	"Wang", "Washington", "Weber", "Whitfield", "Williams", "Wong", "Wright", "Yamamoto", "Yilmaz", "Young", "Zhang",
}

var judges = []string{"Hon. P. Lindqvist", "Hon. A. Mensah", "Hon. R. Castellanos", "Hon. J. Whitaker", "Hon. S. Iyer", "Hon. M. Okonkwo", "Hon. L. Brandt"}

// Generate makes nCases cases. About one party in ten appears in more than one case.
func Generate(seed uint64, nCases int) *Data {
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	d := &Data{byParty: map[string][]int{}}
	start := time.Date(2018, 1, 2, 0, 0, 0, 0, time.UTC)
	span := int(time.Date(2027, 3, 16, 0, 0, 0, 0, time.UTC).Sub(start).Hours() / 24)
	total := 0
	for _, p := range practices {
		total += p.weight
	}
	newParty := func() int {
		p := Party{
			ID:        uuid(rng),
			GivenName: givenNames[rng.IntN(len(givenNames))],
			Family:    familyNames[rng.IntN(len(familyNames))],
			BirthYear: 1935 + rng.IntN(75),
		}
		d.Parties = append(d.Parties, p)
		return len(d.Parties) - 1
	}
	for i := 0; i < nCases; i++ {
		w := rng.IntN(total)
		var pr practice
		for _, p := range practices {
			if w < p.weight {
				pr = p
				break
			}
			w -= p.weight
		}
		opened := start.AddDate(0, 0, rng.IntN(span))
		var parts []Participation
		var named []Party
		for _, role := range pr.roles {
			if role == "Minor child" && rng.IntN(2) == 0 {
				continue
			}
			var idx int
			if len(d.Parties) > 50 && rng.IntN(10) == 0 {
				idx = rng.IntN(len(d.Parties)) // a party seen before
			} else {
				idx = newParty()
			}
			parts = append(parts, Participation{PartyID: d.Parties[idx].ID, Role: role})
			named = append(named, d.Parties[idx])
		}
		for len(named) < 2 {
			named = append(named, named[0])
		}
		c := Case{
			ID:           uuid(rng),
			Number:       pr.prefix, // completed below, once cases are in opening order
			Practice:     pr.key,
			TypeLabel:    pr.label,
			Caption:      pr.caption(named),
			State:        pr.states[rng.IntN(len(pr.states))],
			Opened:       opened,
			Judge:        judges[rng.IntN(len(judges))],
			Confidential: pr.key == "family" || pr.key == "guardianship_conservatorship" && rng.IntN(3) == 0,
			Parties:      parts,
		}
		n := 2 + rng.IntN(len(pr.docket)-1)
		day := opened
		for k := 0; k < n; k++ {
			c.Docket = append(c.Docket, DocketEntry{Number: k + 1, Entered: day, Text: pr.docket[k]})
			day = day.AddDate(0, 0, 3+rng.IntN(60))
		}
		d.Cases = append(d.Cases, c)
	}
	// Number cases in opening order within each prefix and year, then list newest first.
	sort.SliceStable(d.Cases, func(i, j int) bool { return d.Cases[i].Opened.Before(d.Cases[j].Opened) })
	seq := map[string]int{}
	for i := range d.Cases {
		c := &d.Cases[i]
		key := fmt.Sprintf("%s-%d", c.Number, c.Opened.Year())
		seq[key]++
		c.Number = fmt.Sprintf("%s-%06d", key, seq[key])
	}
	sort.SliceStable(d.Cases, func(i, j int) bool { return d.Cases[i].Opened.After(d.Cases[j].Opened) })
	for i, c := range d.Cases {
		for _, p := range c.Parties {
			d.byParty[p.PartyID] = append(d.byParty[p.PartyID], i)
		}
	}
	d.addCalendar()
	return d
}

func uuid(rng *rand.Rand) string {
	var b [16]byte
	for i := range b {
		b[i] = byte(rng.Uint32())
	}
	b[6] = b[6]&0x0f | 0x40 // version 4 layout
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
