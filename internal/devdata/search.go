package devdata

import (
	"sort"
	"strings"
	"unicode"
)

// Hit is one search result: a case, or a party with the case to open.
type Hit struct {
	Kind     string // "case" or "party"
	ID       string // the case or party ID
	Title    string
	Subtitle string
	CaseID   string
	rank     int
	opened   int64
}

type entry struct {
	kind   string
	index  int      // into Cases or Parties
	tokens []string // lower-case words; case numbers also without dashes
}

// Index answers prefix searches over case captions, case numbers, and party names.
type Index struct {
	d       *Data
	entries []entry
}

// NewIndex builds the search index.
func NewIndex(d *Data) *Index {
	ix := &Index{d: d}
	for i, c := range d.Cases {
		num := strings.ToLower(c.Number)
		toks := append(words(c.Caption), num, strings.ReplaceAll(num, "-", ""))
		ix.entries = append(ix.entries, entry{"case", i, toks})
	}
	for i, p := range d.Parties {
		if len(d.byParty[p.ID]) == 0 {
			continue
		}
		ix.entries = append(ix.entries, entry{"party", i, words(p.Name())})
	}
	return ix
}

func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' })
}

// Search returns up to limit hits where every query word is a prefix of some
// word of the entry. Exact case-number prefixes rank first, then parties and
// cases whose first word matches, then newest cases first.
func (ix *Index) Search(q string, limit int) []Hit {
	terms := words(q)
	if len(terms) == 0 || limit <= 0 {
		return nil
	}
	var hits []Hit
	for _, e := range ix.entries {
		rank, ok := match(terms, e.tokens)
		if !ok {
			continue
		}
		hits = append(hits, ix.hit(e, rank))
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].rank != hits[j].rank {
			return hits[i].rank < hits[j].rank
		}
		return hits[i].opened > hits[j].opened
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

// match reports whether every term prefixes some token, and a rank (lower is better).
func match(terms, tokens []string) (int, bool) {
	rank := 2
	for ti, t := range terms {
		found := false
		for ki, k := range tokens {
			if strings.HasPrefix(k, t) {
				found = true
				if ti == 0 && strings.ContainsAny(k, "0123456789") {
					rank = 0 // case number
				} else if ti == 0 && ki == 0 && rank > 1 {
					rank = 1
				}
				break
			}
		}
		if !found {
			return 0, false
		}
	}
	return rank, true
}

func (ix *Index) hit(e entry, rank int) Hit {
	if e.kind == "case" {
		c := ix.d.Cases[e.index]
		return Hit{Kind: "case", ID: c.ID, Title: c.Caption, Subtitle: c.Number + " · " + c.TypeLabel + " · " + c.State,
			CaseID: c.ID, rank: rank, opened: c.Opened.Unix()}
	}
	p := ix.d.Parties[e.index]
	cases := ix.d.byParty[p.ID]
	latest := ix.d.Cases[cases[0]]
	role := ""
	for _, pt := range latest.Parties {
		if pt.PartyID == p.ID {
			role = pt.Role
		}
	}
	sub := role + " in " + latest.Number
	if len(cases) > 1 {
		sub += " and " + itoa(len(cases)-1) + " more"
	}
	return Hit{Kind: "party", ID: p.ID, Title: p.Name(), Subtitle: sub, CaseID: latest.ID, rank: rank, opened: latest.Opened.Unix()}
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}
