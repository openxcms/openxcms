package uigen

import (
	"slices"
	"strings"
	"testing"
)

// The example's Reports view has a report for every nav item, and the
// validator refuses the ways a report pane can be wrong.
func TestReportPaneValidation(t *testing.T) {
	reportsView := func(s *Spec) (View, *Pane, *Pane) {
		v := s.Views["reports"]
		panes := slices.Clone(v.Panes)
		v.Panes = panes
		s.Views["reports"] = v
		return v, &v.Panes[0], &v.Panes[1]
	}
	cases := []struct {
		name, want string
		breakIt    func(nav, rep *Pane)
	}{
		{"a nav item without a report", `has no report for the nav item "extra"`, func(nav, rep *Pane) {
			nav.Items = append(slices.Clone(nav.Items), NavEntry{ID: "extra", Label: "Extra"})
		}},
		{"a report without a nav item", `is not an item of the nav pane before it`, func(nav, rep *Pane) {
			rep.Reports = slices.Clone(rep.Reports)
			rep.Reports[0].ID = "orphan"
		}},
		{"a pie chart", `must be bars or columns`, func(nav, rep *Pane) {
			rep.Reports = slices.Clone(rep.Reports)
			rep.Reports[0].Charts = slices.Clone(rep.Reports[0].Charts)
			rep.Reports[0].Charts[0].Type = "pie"
		}},
		{"a chart with value and series", `needs a value or series, not both`, func(nav, rep *Pane) {
			rep.Reports = slices.Clone(rep.Reports)
			rep.Reports[0].Charts = slices.Clone(rep.Reports[0].Charts)
			rep.Reports[0].Charts[0].Series = []ChartSeries{{Label: "A", Value: "a"}}
		}},
		{"a listing that is not a table", `must be table`, func(nav, rep *Pane) {
			rep.Reports = slices.Clone(rep.Reports)
			rep.Reports[0].Listing.Type = "fields"
		}},
		{"a report with no figures", `needs at least one figure`, func(nav, rep *Pane) {
			rep.Reports = slices.Clone(rep.Reports)
			rep.Reports[0].Stats = nil
		}},
		{"an unknown formatter", `unknown formatter "ratio"`, func(nav, rep *Pane) {
			rep.Reports = slices.Clone(rep.Reports)
			rep.Reports[0].Stats = []Stat{{Label: "Rate", Value: "{stats.rate|ratio}"}}
		}},
		{"items and a source", `a nav pane with items has no source`, func(nav, rep *Pane) {
			nav.Source = "/api/v1/reports"
		}},
		{"a report pane after a nav pane with a source", `a report pane follows a nav pane with items`, func(nav, rep *Pane) {
			nav.Items = nil
			nav.Source = "/api/v1/report-list"
		}},
	}
	if err := Validate(loadExample(t)); err != nil {
		t.Fatalf("the example is invalid: %v", err)
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := loadExample(t)
			_, nav, rep := reportsView(s)
			c.breakIt(nav, rep)
			err := Validate(s)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want an error containing %q, got %v", c.want, err)
			}
		})
	}
}

// Report labels are translatable: the catalog template lists them, and a
// localized spec carries the translations.
func TestReportTextsAreTranslated(t *testing.T) {
	s := loadExample(t)
	texts := s.ExtractTexts()
	for _, want := range []string{"Clearance rate", "Court performance", "Filed and disposed by month", "Active cases, oldest first", "Days pending"} {
		if !slices.Contains(texts, want) {
			t.Errorf("ExtractTexts is missing %q", want)
		}
	}
	s.Localize(map[string]string{"Clearance rate": "Tasa de resolución", "Court performance": "Desempeño del tribunal", "Filed": "Presentados"})
	v := s.Views["reports"]
	var nav NavEntry
	for _, it := range v.Panes[0].Items {
		if it.ID == "clearance" {
			nav = it
		}
	}
	if nav.Label != "Tasa de resolución" || nav.Group != "Desempeño del tribunal" {
		t.Errorf("nav entry not localized: %+v", nav)
	}
	for _, r := range v.Panes[1].Reports {
		if r.ID == "clearance" && r.Charts[0].Series[0].Label != "Presentados" {
			t.Errorf("chart series not localized: %+v", r.Charts[0].Series)
		}
	}
}
