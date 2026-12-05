package api

import "testing"

func TestAccessHelpers(t *testing.T) {
	for _, c := range []struct {
		level string
		want  bool
	}{{"open", false}, {"hidden", false}, {"confidential", true}, {"sealed", true}} {
		if audited(c.level) != c.want {
			t.Errorf("audited(%s)", c.level)
		}
	}
	r := caseRow{Caption: "In re Fictional", Disclosure: levelSealed}
	r.mask()
	if r.Caption != sealedCaption || r.FullCaption != "In re Fictional" {
		t.Errorf("mask %+v", r)
	}
	r = caseRow{Caption: "In re Fictional", Disclosure: levelConfidential}
	r.mask()
	if r.Caption != "In re Fictional" {
		t.Errorf("a confidential caption was masked")
	}
	if got := zoned("2027-03-04T09:00:00America/Los_Angeles"); got != "2027-03-04T09:00:00-08:00" {
		t.Errorf("zoned %s", got)
	}
	if withdrawnKey("filing", "x") != "task/filing-x" || withdrawnKey("party", "x") != "" {
		t.Error("withdrawnKey")
	}
}
