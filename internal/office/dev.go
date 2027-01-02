package office

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/testenv"
)

// DevPerson is a fictional external account of the development seed
// (migrations/dev-seed/0007, 0012, and 0013).
type DevPerson struct {
	ID     string `json:"userId"`
	Name   string `json:"displayName"`
	Office string `json:"office"`
	Role   string `json:"role"`
}

const (
	devFirm   = "Bellamy & Raman (fictional law firm)"
	devCounty = "Fictional County Attorney's Office"
	devAgency = "Fictional County Community Supervision"
)

// DevPeople are two law offices and a supervision agency that share one
// service and database, and a person the agency supervises.
var DevPeople = []DevPerson{
	{"3f6d2b8a-1c4e-4a7f-9b2d-8e5c1a7f4d44", "Marcus Bellamy", devFirm, "admin"},
	{"5a1e7c30-2b94-4d18-8f6a-0c3d9e5b7a01", "Priya Raman", devFirm, "attorney"},
	{"5a1e7c30-2b94-4d18-8f6a-0c3d9e5b7a02", "Tomas Lindqvist", devFirm, "paralegal"},
	{"5a1e7c30-2b94-4d18-8f6a-0c3d9e5b7a03", "Naomi Achterberg", devCounty, "admin"},
	{"5a1e7c30-2b94-4d18-8f6a-0c3d9e5b7a04", "Julian Osei", devCounty, "attorney"},
	{"5a1e7c30-2b94-4d18-8f6a-0c3d9e5b7a05", "Dana Whitlock", devCounty, "investigator"},
	{"5a1e7c30-2b94-4d18-8f6a-0c3d9e5b7a06", "Elena Marsh", devCounty, "advocate"},
	{"5a1e7c30-2b94-4d18-8f6a-0c3d9e5b7a07", "Odette Farrow", devAgency, "admin"},
	{"5a1e7c30-2b94-4d18-8f6a-0c3d9e5b7a08", "Ruben Castellane", devAgency, "supervisor"},
	{"5a1e7c30-2b94-4d18-8f6a-0c3d9e5b7a09", "Mina Okonjo", devAgency, "officer"},
	{"5a1e7c30-2b94-4d18-8f6a-0c3d9e5b7a10", "Theo Lindgren", devAgency, "caseManager"},
	{"5a1e7c30-2b94-4d18-8f6a-0c3d9e5b7a11", "Casey Ambrose", devAgency, clientRole},
}

// clientRole marks the sample person who is supervised, not a member.
const clientRole = "client"

// DevSessions stands in for sign-in in development: the visitor chooses
// which fictional person to be. It must never run elsewhere.
type DevSessions struct{ Base string }

const devCookie = "office_dev_person"

func (d DevSessions) User(r *http.Request) string {
	if !testenv.Enabled() {
		return ""
	}
	if c, err := r.Cookie(devCookie); err == nil && slices.ContainsFunc(DevPeople, func(p DevPerson) bool { return p.ID == c.Value }) {
		return c.Value
	}
	return DevPeople[0].ID
}

// Who never fails: a development person is chosen by a cookie.
func (d DevSessions) Who(r *http.Request) (string, error) { return d.User(r), nil }

func (d DevSessions) SameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site == "same-origin"
	}
	u, err := url.Parse(r.Header.Get("Origin"))
	return err == nil && u.Host != "" && u.Host == r.Host
}

func (d DevSessions) Routes(mux *http.ServeMux, api string) {
	mux.HandleFunc("GET "+api+"/auth/people", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"people": DevPeople})
	})
	mux.HandleFunc("GET "+api+"/auth/signin", func(w http.ResponseWriter, r *http.Request) {
		if as := r.URL.Query().Get("as"); slices.ContainsFunc(DevPeople, func(p DevPerson) bool { return p.ID == as }) {
			http.SetCookie(w, &http.Cookie{Name: devCookie, Value: as, Path: d.Base + "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: r.Header.Get("X-Forwarded-Proto") == "https"})
		}
		http.Redirect(w, r, d.Base+"/", http.StatusSeeOther)
	})
}

// SeedDev makes the three development offices and their fictional work, once.
// It goes through the same checks as a request.
func (s *Server) SeedDev(ctx context.Context) error {
	if !testenv.Enabled() {
		return fmt.Errorf("the sample offices are for %s=DEV only", testenv.Var)
	}
	for _, first := range []DevPerson{DevPeople[0], DevPeople[3], DevPeople[7]} {
		var has bool
		if err := s.begin(ctx, "", first.ID, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM office)`).Scan(&has)
		}); err != nil {
			return err
		}
		if has {
			continue
		}
		// All of a sample office or none, so a failed start leaves no half.
		if err := s.begin(ctx, "", first.ID, func(tx pgx.Tx) error {
			kind := Law
			if first.Office == devAgency {
				kind = Supervision
			}
			id, err := create(ctx, tx, first.Office, kind, uuid.MustParse(first.ID), first.Name)
			if err != nil {
				return err
			}
			q := &request{ctx, tx, &http.Request{Method: http.MethodPost, URL: &url.URL{Path: "/seed"}}, Member{UserID: first.ID, Name: first.Name, Role: "admin", OfficeID: id, Office: first.Office, Type: kind}}
			return s.seed(q, first.Office == devCounty)
		}); err != nil {
			return fmt.Errorf("sample office: %w", err)
		}
	}
	return nil
}

func (s *Server) seed(q *request, county bool) error {
	var failed error
	add := func(kind, matter, values string) string {
		if failed != nil {
			return ""
		}
		var in map[string]any
		d := json.NewDecoder(strings.NewReader(values))
		d.UseNumber()
		if err := d.Decode(&in); err != nil {
			failed = fmt.Errorf("%s: %w", kind, err)
			return ""
		}
		id, _, err := s.create(q, q.kindOf(kind), matter, in, act{})
		if err != nil {
			failed = fmt.Errorf("%s: %w", kind, err)
		}
		return id
	}
	// day is a date near today, so the samples never go stale at first.
	day := func(n int) string { return s.today().AddDays(n).String() }
	at := func(n int, hour int) string {
		t := s.cfg.Now().AddDate(0, 0, n)
		if zone, err := s.cfg.Calendar.Location(s.today()); err == nil {
			t = t.In(zone)
		}
		return time.Date(t.Year(), t.Month(), t.Day(), hour, 0, 0, 0, t.Location()).Format(time.RFC3339)
	}
	for _, p := range DevPeople {
		if p.Office == q.me.Office && p.ID != q.me.UserID && p.Role != clientRole {
			add("member", "", fmt.Sprintf(`{"userId":%q,"displayName":%q,"role":%q}`, p.ID, p.Name, p.Role))
		}
	}
	if q.me.Type == Supervision {
		seedAgency(add, day, at)
		return failed
	}
	add("template", "", `{"name":"Client letter","kind":"correspondence","body":"{{office.name}}\n{{today}}\n\n{{contact.name}}\n{{contact.address}}\n\nRe: {{matter.title}} ({{matter.number}})\n\nDear {{contact.name}}:\n\n{{ask.Message}}\n\n{{me.name}}"}`)
	add("template", "", `{"name":"Subpoena","kind":"other","body":"# SUBPOENA\n\nCase {{court.number}}: {{matter.title}}\n\nTo: {{contact.name}}, {{contact.address}}\n\nYou are commanded to appear on {{ask.Appear on}} to testify.\n\nIssued {{today}} by {{me.name}}, {{office.name}}"}`)
	if !county {
		add("step", "", `{"stage":"intake","makes":"task","title":"Send the engagement letter","kind":"general","period":3,"periodUnit":"courtDays","assignTo":"lead"}`)
		add("step", "", `{"stage":"discovery","makes":"deadline","title":"Serve discovery responses","kind":"discovery","period":30,"periodUnit":"days","assignTo":"lead","basis":"Example rule 26 (fictional)"}`)
		add("statisticField", "", `{"name":"Referral source","answers":"Former client, Bar referral, Website, Other"}`)
		client := add("contact", "", `{"name":"Harriet Solano","phone":"555-0142","email":"harriet.solano@example.invalid","address":"12 Fictional Lane"}`)
		other := add("contact", "", `{"name":"Lionel Pratt","aliases":"Lonnie Pratt"}`)
		company := add("contact", "", `{"kind":"organization","name":"Northgate Storage Example Co."}`)
		m := add("matter", "", `{"title":"Guardianship of Edwin Solano","practice":"guardianship","side":"petitioner","stage":"intake","summary":"The daughter asks to be guardian of her father."}`)
		add("participant", m, `{"contact":"`+client+`","role":"client"}`)
		add("participant", m, `{"contact":"`+other+`","role":"interestedPerson"}`)
		add("assignment", m, `{"member":"`+DevPeople[2].ID+`","role":"paralegal"}`)
		add("event", m, `{"title":"Client meeting","kind":"meeting","startsAt":"`+at(2, 10)+`","location":"Office","attendee":"`+q.me.UserID+`","contact":"`+client+`"}`)
		add("task", m, `{"title":"Request medical records","assignee":"`+DevPeople[2].ID+`","dueOn":"`+day(5)+`"}`)
		add("time", m, `{"member":"`+q.me.UserID+`","workedOn":"`+day(0)+`","minutes":45,"category":"clientContact","billable":true}`)
		add("expense", m, `{"category":"filingFee","payee":"Fictional Superior Court","amount":43500,"incurredOn":"`+day(0)+`"}`)
		c := add("matter", "", `{"title":"Solano v. Northgate Storage Example Co.","practice":"civil","side":"plaintiff","stage":"discovery","weight":2}`)
		add("participant", c, `{"contact":"`+client+`","role":"client"}`)
		add("participant", c, `{"contact":"`+company+`","role":"opposingParty"}`)
		add("deadline", c, `{"title":"Statute of limitations","kind":"limitation","triggerOn":"`+day(-300)+`","period":2,"periodUnit":"years","basis":"Example code 340 (fictional)"}`)
		return failed
	}
	add("offense", "", `{"statute":"Fict. Pen. 211","description":"Robbery","level":"felony","language":"On or about {{matter.referredOn}}, {{people.defendant}} took property from {{people.victim}} by force or fear."}`)
	add("offense", "", `{"statute":"Fict. Pen. 488","description":"Petty theft","level":"misdemeanor","language":"{{people.defendant}} took property of {{people.victim}}."}`)
	add("template", "", `{"name":"Complaint","kind":"charging","practice":"criminal","body":"# COMPLAINT\n\nThe People v. {{people.defendant}}\n{{matter.number}}\n\nThe undersigned charges:\n\n{{charges}}\n\nDated {{today}}\n\n{{me.name}}"}`)
	add("step", "", `{"stage":"charging","practice":"criminal","makes":"task","title":"Decide charges","kind":"review","period":2,"periodUnit":"courtDays","assignTo":"lead"}`)
	add("step", "", `{"stage":"pretrial","practice":"criminal","makes":"deadline","title":"Speedy trial","kind":"speedyTrial","period":60,"periodUnit":"days","assignTo":"lead","basis":"Example speedy trial rule (fictional)"}`)
	add("step", "", `{"stage":"discovery","practice":"criminal","makes":"task","title":"Produce discovery to the defense","kind":"disclosure","period":10,"periodUnit":"courtDays","assignTo":"paralegal"}`)
	add("statisticField", "", `{"name":"Domestic violence","answers":"Yes, No","practice":"criminal"}`)
	add("statisticField", "", `{"name":"Grant","answers":"None, Victim services grant, Traffic safety grant"}`)
	def := add("contact", "", `{"name":"Garrett Fenwick","aliases":"G. Fenn","birthDate":"1994-03-02"}`)
	vic := add("contact", "", `{"name":"Alma Reyes-Doe","protected":true,"pseudonym":"Victim A","phone":"555-0177","address":"Confidential (fictional)"}`)
	off := add("contact", "", `{"name":"Officer Peter Stoll","organization":"Fictional Police Department","credibility":"Sustained finding in a fictional 2024 internal inquiry."}`)
	counsel := add("contact", "", `{"name":"Marcus Bellamy","organization":"Bellamy & Raman (fictional law firm)","email":"marcus.bellamy@example.invalid"}`)
	m := add("matter", "", `{"title":"People v. Garrett Fenwick","practice":"criminal","side":"prosecution","stage":"charging","referredBy":"Fictional Police Department","referredOn":"`+day(-3)+`","inCustody":true,"priority":"high","otherNumbers":"FPD 27-0419"}`)
	add("assignment", m, `{"member":"`+DevPeople[4].ID+`","role":"second"}`)
	add("assignment", m, `{"member":"`+DevPeople[5].ID+`","role":"investigator"}`)
	add("assignment", m, `{"member":"`+DevPeople[6].ID+`","role":"advocate"}`)
	add("participant", m, `{"contact":"`+def+`","role":"defendant","representedBy":"Marcus Bellamy"}`)
	add("participant", m, `{"contact":"`+vic+`","role":"victim","notify":true,"notifyBy":"phone"}`)
	add("participant", m, `{"contact":"`+off+`","role":"officer"}`)
	add("participant", m, `{"contact":"`+counsel+`","role":"opposingCounsel"}`)
	add("charge", m, `{"countNumber":1,"statute":"Fict. Pen. 211","description":"Robbery","level":"felony","lead":true,"referredAs":"Fict. Pen. 211","defendant":"`+def+`","incidentOn":"`+day(-4)+`"}`)
	add("evidence", m, `{"tag":"FPD-27-0419-01","description":"Store camera recording","kind":"video","source":"Fictional Police Department","receivedOn":"`+day(-2)+`","location":"Evidence room, shelf 4","discoverable":"yes"}`)
	add("event", m, `{"title":"Charging meeting","kind":"meeting","startsAt":"`+at(1, 9)+`","attendee":"`+q.me.UserID+`"}`)
	add("event", m, `{"title":"Interview with Officer Stoll","kind":"interview","startsAt":"`+at(1, 9)+`","attendee":"`+DevPeople[5].ID+`","contact":"`+off+`"}`)
	add("task", m, `{"title":"Get the lab report","kind":"investigation","assignee":"`+DevPeople[5].ID+`","dueOn":"`+day(4)+`"}`)
	add("victimService", m, `{"contact":"`+vic+`","service":"information","providedOn":"`+day(-1)+`","note":"Explained rights and the next hearing."}`)
	add("restitution", m, `{"contact":"`+vic+`","owedBy":"`+def+`","description":"Phone and wallet","claimed":82500}`)
	add("expense", m, `{"category":"expert","payee":"Fictional Video Lab","amount":120000,"incurredOn":"`+day(0)+`","funding":"General fund"}`)
	return failed
}
