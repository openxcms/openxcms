// Package dataarea serves the report binder and saves presentation choices.
// Court data always comes from the workspace reports API, under the viewer's session.
package dataarea

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"openxcms/internal/configarea"
	"openxcms/internal/reports"
	"openxcms/internal/uigen"
	"openxcms/ui/roles"
)

type Catalog struct {
	Warehouse []string                `json:"warehouse"`
	Items     []uigen.NavEntry        `json:"items"`
	Reports   map[string]uigen.Report `json:"reports"`
	Roles     map[string]string       `json:"roles"`
	Zone      string                  `json:"zone"`
	Queries   map[string]string       `json:"queries"` // each report's query over the database tables
}

func loadCatalog(path string, translations map[string]string) (*Catalog, error) {
	spec, err := uigen.Load(path)
	if err != nil {
		return nil, err
	}
	if err = uigen.Validate(spec); err != nil {
		return nil, err
	}
	c := &Catalog{Reports: map[string]uigen.Report{}, Roles: roles.LabelsForView("reports"), Zone: spec.App.TimeZone}
	if translations != nil {
		spec.Localize(translations)
		for id, label := range c.Roles {
			if t := translations[label]; t != "" {
				c.Roles[id] = t
			}
		}
	}
	for _, p := range spec.Views["reports"].Panes {
		c.Items = append(c.Items, p.Items...)
		for _, r := range p.Reports {
			c.Reports[r.ID] = r
		}
	}
	if len(c.Items) != len(reports.IDs) || len(c.Reports) != len(reports.IDs) {
		return nil, errors.New("report catalog does not cover all reports")
	}
	for _, item := range c.Items {
		if reports.Warehouse(item.ID) {
			c.Warehouse = append(c.Warehouse, item.ID)
		}
		if !reports.Known(item.ID) || c.Reports[item.ID].ID == "" {
			return nil, errors.New("unknown report template")
		}
	}
	return c, nil
}

func catalogs(spec, es string) (map[string]*Catalog, error) {
	raw, err := os.ReadFile(es)
	if err != nil {
		return nil, err
	}
	var tr map[string]string
	if err = json.Unmarshal(raw, &tr); err != nil {
		return nil, err
	}
	queries, err := reportQueries()
	if err != nil {
		return nil, err
	}
	out := map[string]*Catalog{}
	for lang, labels := range map[string]map[string]string{"en": nil, "es": tr} {
		out[lang], err = loadCatalog(spec, labels)
		if err != nil {
			return nil, err
		}
		out[lang].Queries = queries
	}
	return out, nil
}

// The keys are stable bindings from the spec, independent of language and
// position. Listing SQL runs only over the viewer's disclosed rows.
type Layout struct {
	Integration string   `json:"integration,omitempty"`
	SQL         *string  `json:"sql,omitempty"`
	Backlinks   []string `json:"backlinks,omitempty"`
	Name        string   `json:"name"`
	Mode        string   `json:"mode"`
	Figures     []string `json:"figures"`
	Charts      []string `json:"charts"`
	Columns     []string `json:"columns"`
	ViewRoles   []string `json:"viewRoles"`
	EditRoles   []string `json:"editRoles"`
}

type Copy struct {
	Delivered *time.Time `json:"delivered,omitempty"`
	Schedule  *Schedule  `json:"schedule,omitempty"`
	NextRun   *time.Time `json:"nextRun,omitempty"`
	LastSent  *time.Time `json:"lastSent,omitempty"`
	RetryAt   *time.Time `json:"retryAt,omitempty"`
	ID        string     `json:"id"`
	Revision  int        `json:"revision"`
	Template  string     `json:"template"`
	Owner     bool       `json:"owner"`
	CanEdit   bool       `json:"canEdit"`
	Layout
	ownerID string
}

func subset[T any](keys []string, choices []T, key func(T) string) bool {
	if keys == nil || len(keys) > len(choices) {
		return false
	}
	allowed := map[string]bool{}
	for _, v := range choices {
		allowed[key(v)] = true
	}
	for _, k := range keys {
		if !allowed[k] {
			return false
		}
		delete(allowed, k)
	}
	return true
}

func (c *Catalog) valid(id string, l Layout) bool {
	r, ok := c.Reports[id]
	if !ok || l.Name == "" || utf8.RuneCountInString(l.Name) > 100 || strings.IndexFunc(l.Name, unicode.IsControl) >= 0 ||
		(l.Mode != "dashboard" && l.Mode != "listing") || len(l.Columns) == 0 ||
		l.ViewRoles == nil || l.EditRoles == nil {
		return false
	}
	dashboard := len(l.Figures)+len(l.Charts) > 0
	if l.Integration != "" {
		if dashboard || l.Mode != "listing" || l.SQL == nil || *l.SQL == "" {
			return false
		}
	} else if !dashboard {
		return false
	}
	if !c.validQuery(id, l.SQL, l.Backlinks) {
		return false
	}
	seen := map[string]bool{}
	for _, list := range [][]string{l.ViewRoles, l.EditRoles} {
		for _, role := range list {
			if c.Roles[role] == "" || seen[role] {
				return false
			}
			seen[role] = true
		}
	}
	return subset(l.Figures, r.Stats, func(s uigen.Stat) string { return s.Value }) &&
		subset(l.Charts, r.Charts, func(ch uigen.Chart) string { return ch.Items }) &&
		subset(l.Columns, r.Listing.Columns, func(col uigen.Column) string { return col.Value })
}

func (c *Copy) authorize(v configarea.Viewer) bool {
	c.Owner = c.ownerID == v.UserID
	c.CanEdit = c.Owner || slices.ContainsFunc(v.Roles, func(name string) bool { return slices.Contains(c.EditRoles, name) })
	return c.CanEdit || slices.ContainsFunc(v.Roles, func(name string) bool { return slices.Contains(c.ViewRoles, name) })
}

// isQuery reports whether text starts as a query, SELECT or WITH. The
// browser's worker checks the rest, where it runs.
func isQuery(text string) bool {
	words := strings.Fields(text)
	return len(words) > 1 && (strings.EqualFold(words[0], "select") || strings.EqualFold(words[0], "with"))
}

// Backlinks describe related listing fields. They confer no data access.
func (c *Catalog) validQuery(id string, sql *string, links []string) bool {
	if sql != nil && *sql != "" {
		text := strings.TrimSpace(*sql)
		if !isQuery(text) || utf8.RuneCountInString(*sql) > maxSQL || strings.ContainsRune(text, 0) {
			return false
		}
	}
	if len(links) > 64 {
		return false
	}
	hasField := func(template, field string) bool {
		for _, col := range c.Reports[template].Listing.Columns {
			key, _, _ := strings.Cut(strings.Trim(col.Value, "{}"), "|")
			if key == field {
				return true
			}
		}
		return false
	}
	seen := map[string]bool{}
	for _, link := range links {
		field, target, _ := strings.Cut(link, "=")
		template, other, _ := strings.Cut(target, ".")
		if seen[link] || !hasField(id, field) || !hasField(template, other) {
			return false
		}
		seen[link] = true
	}
	return true
}
