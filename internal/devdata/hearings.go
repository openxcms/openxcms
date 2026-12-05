package devdata

import (
	"fmt"
	"sort"
	"time"
	_ "time/tzdata" // the court's time zone, wherever the tests run
)

// Counties of the fictional Riverside State. A case is filed in one of them.
var Counties = []string{"Alder", "Cedar Falls", "Harrow", "Juniper", "Marlow", "Riverbend", "Stillwater"}

// CourtZone is the court calendar's time zone.
var CourtZone = mustZone("America/Los_Angeles")

func mustZone(name string) *time.Location {
	z, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return z
}

// Hearing is one scheduled court event in a case.
type Hearing struct {
	ID        string
	CaseID    string
	Type      string
	Start     time.Time // in CourtZone
	Courtroom string
	Judge     string
	Status    string // Scheduled, Held, Continued, or Vacated
}

// ProtectiveOrder is a restraining order issued in a case. Its parties are
// the case's; the order itself records only its number, kind, and dates.
type ProtectiveOrder struct {
	Number  string // court-issued, such as PO-2026-000123
	CaseID  string
	Type    string
	Status  string // Temporary, Active, Expired, or Dismissed
	Issued  time.Time
	Expires time.Time
}

var hearingTypes = map[string][]string{
	"criminal":                     {"Arraignment", "Pretrial conference", "Trial readiness conference", "Sentencing hearing"},
	"civil":                        {"Case management conference", "Motion hearing", "Trial setting conference"},
	"family":                       {"Request for order hearing", "Custody mediation", "Status conference"},
	"probate":                      {"Hearing on petition for probate", "Review hearing", "Hearing on final account"},
	"guardianship_conservatorship": {"Hearing on petition for appointment", "Review of conservatorship", "Hearing on account"},
}

var slots = [][2]int{{8, 30}, {9, 0}, {10, 30}, {13, 30}, {14, 0}, {15, 30}}

// addCalendar gives each case its county, hearings, and any protective
// order. It draws from each case's ID, not the generator, so the rest of
// the fixture is unchanged by it.
func (d *Data) addCalendar() {
	d.hearingsOf = map[string][]int{}
	for i := range d.Cases {
		c := &d.Cases[i]
		h := Hash(c.ID)
		c.County = Counties[h%uint64(len(Counties))]
		types := hearingTypes[c.Practice]
		n := int(h>>8%3) + 1
		day := localDate(c.Opened).AddDate(0, 0, 21+int(h>>16%30))
		for k := 0; k < n && k < len(types); k++ {
			for day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
				day = day.AddDate(0, 0, 1)
			}
			slot := slots[(h>>(24+uint(k)*3))%uint64(len(slots))]
			start := time.Date(day.Year(), day.Month(), day.Day(), slot[0], slot[1], 0, 0, CourtZone)
			status := "Scheduled"
			if start.Before(FixtureNow) {
				status = "Held"
				if (h>>(40+uint(k)))%7 == 0 {
					status = "Continued"
				}
			} else if (h>>(48+uint(k)))%11 == 0 {
				status = "Vacated"
			}
			hr := Hearing{ID: fmt.Sprintf("h-%s-%d", c.ID[:8], k+1), CaseID: c.ID, Type: types[k], Start: start,
				Courtroom: fmt.Sprintf("Dept. %d", 1+(h>>32)%12), Judge: c.Judge, Status: status}
			d.hearingsOf[c.ID] = append(d.hearingsOf[c.ID], len(d.Hearings))
			d.Hearings = append(d.Hearings, hr)
			day = day.AddDate(0, 0, 28+int((h>>(20+uint(k)*2))%40))
		}
		if po := protectiveOrder(*c, h); po != nil {
			d.ProtectiveOrders = append(d.ProtectiveOrders, *po)
		}
	}
	// Number orders in issue order within each year, then list newest first.
	sort.SliceStable(d.ProtectiveOrders, func(i, j int) bool { return d.ProtectiveOrders[i].Issued.Before(d.ProtectiveOrders[j].Issued) })
	seq := map[int]int{}
	for i := range d.ProtectiveOrders {
		o := &d.ProtectiveOrders[i]
		seq[o.Issued.Year()]++
		o.Number = fmt.Sprintf("PO-%d-%06d", o.Issued.Year(), seq[o.Issued.Year()])
	}
	sort.SliceStable(d.ProtectiveOrders, func(i, j int) bool { return d.ProtectiveOrders[i].Issued.After(d.ProtectiveOrders[j].Issued) })
}

func protectiveOrder(c Case, h uint64) *ProtectiveOrder {
	var kind string
	var years int
	switch {
	case c.Practice == "family" && h>>56%4 == 0:
		kind, years = "Domestic violence restraining order", 3
	case c.Practice == "civil" && h>>56%12 == 0:
		kind, years = "Civil harassment restraining order", 2
	case c.Practice == "guardianship_conservatorship" && h>>56%8 == 0:
		kind, years = "Elder or dependent adult abuse restraining order", 2
	default:
		return nil
	}
	issued := localDate(c.Opened).AddDate(0, 0, int(h>>44%10))
	o := &ProtectiveOrder{CaseID: c.ID, Type: kind, Issued: issued, Expires: issued.AddDate(years, 0, 0)}
	switch {
	case h>>50%9 == 0:
		o.Status = "Dismissed"
	case o.Expires.Before(FixtureNow):
		o.Status = "Expired"
	case FixtureNow.Sub(issued) < 25*24*time.Hour:
		o.Status, o.Expires = "Temporary", issued.AddDate(0, 0, 25)
	default:
		o.Status = "Active"
	}
	return o
}

// localDate is the court-calendar date of a date-only instant.
func localDate(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, CourtZone)
}

// HearingsOf returns the indexes into Hearings of a case's hearings, in date order.
func (d *Data) HearingsOf(caseID string) []int { return d.hearingsOf[caseID] }
