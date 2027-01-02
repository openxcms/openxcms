package office

import (
	"slices"
	"strings"
)

// Roles of an office's members. An administrator runs the office's setup;
// an attorney or a supervisor approves; an advocate works with victims and
// witnesses. An office has only the roles of its type (officeRoles).
var Roles = []string{"admin", "attorney", "paralegal", "investigator", "advocate", "supervisor", "officer", "caseManager", "staff"}

var (
	everyone  = Roles
	legal     = []string{"admin", "attorney", "paralegal", "supervisor", "officer", "caseManager"}
	attorneys = []string{"admin", "attorney", "supervisor"}
	admins    = []string{"admin"}
	victims   = []string{"admin", "attorney", "paralegal", "advocate", "supervisor", "officer", "caseManager"}
)

// Field is one value of a kind of record. Its JSON name is Name; its
// column is Name in snake case.
type Field struct {
	Name string `json:"name"`
	// Type: line, text, date, instant, integer, number, money, boolean,
	// choice, or the kind of record it names: member, contact, matter, or
	// one of the same matter (document, evidence, event, production).
	Type     string   `json:"type"`
	Options  []string `json:"options,omitempty"`
	Required bool     `json:"required,omitempty"`
	// Default fills a new record's missing value.
	Default any `json:"default,omitempty"`
	// Fixed fields are set by the service, never by a request.
	Fixed bool `json:"fixed,omitempty"`
	// Once fields are given when the record is made and never changed.
	Once bool `json:"once,omitempty"`
}

// Kind is one kind of record an office keeps. The page's forms and lists,
// the checks, and the SQL all come from it.
type Kind struct {
	Name   string   `json:"name"`
	Table  string   `json:"-"`
	Matter bool     `json:"matter"` // a record of one matter
	Read   []string `json:"-"`
	Write  []string `json:"-"`
	Fields []Field  `json:"fields"`
	// List names the fields a list shows, and Sort the column it is in order of.
	List []string `json:"list"`
	Sort string   `json:"-"`
}

func (k *Kind) field(name string) *Field {
	for i := range k.Fields {
		if k.Fields[i].Name == name {
			return &k.Fields[i]
		}
	}
	return nil
}

func column(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r >= 'A' && r <= 'Z' {
			b.WriteByte('_')
			r += 'a' - 'A'
		}
		b.WriteRune(r)
	}
	return b.String()
}

func camel(col string) string {
	parts := strings.Split(col, "_")
	for i := 1; i < len(parts); i++ {
		if parts[i] != "" {
			parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
		}
	}
	return strings.Join(parts, "")
}

func line(n string) Field  { return Field{Name: n, Type: "line"} }
func text(n string) Field  { return Field{Name: n, Type: "text"} }
func date(n string) Field  { return Field{Name: n, Type: "date"} }
func money(n string) Field { return Field{Name: n, Type: "money"} }
func yes(n string) Field   { return Field{Name: n, Type: "boolean", Default: false} }
func of(n, t string) Field { return Field{Name: n, Type: t} }
func pick(n string, options string) Field {
	return Field{Name: n, Type: "choice", Options: strings.Fields(options)}
}
func (f Field) must() Field    { f.Required = true; return f }
func (f Field) or(v any) Field { f.Default = v; return f }
func (f Field) fixed() Field   { f.Fixed = true; return f }
func (f Field) once() Field    { f.Once = true; return f }

const (
	practices = "criminal juvenile civil family probate guardianship dependency traffic forfeiture appeal other"
	sides     = "prosecution defense petitioner respondent plaintiff defendant child agency other"
	stages    = "intake investigation charging pretrial discovery trial sentencing judgment diversion postJudgment appeal closed"
	levels    = "felony misdemeanor infraction petition other"
	levelsOf  = "low normal high urgent"
	unitsOf   = "days courtDays months years"
	disclose  = "undecided yes no"
	approvals = "none requested approved denied"
	services  = "email mail personal sheriff agency portal other"
	limits    = "limitation speedyTrial charging discovery response motion notice appeal other"
	jobs      = "general investigation expert transcript interview review filing disclosure other"
	papers    = "pleading charging motion order correspondence report statement transcript photo audio video contract plea memo other"
)

// Kinds are every kind of record, in the order the page shows them.
var Kinds = []*Kind{
	{Name: "matter", Table: "office_matter", Read: everyone, Write: legal, Sort: "opened_on DESC, number DESC",
		List: []string{"number", "title", "practice", "side", "stage", "status", "openedOn"}, Fields: []Field{
			line("number").fixed(), line("title").must(), pick("practice", practices).must(), pick("side", sides).must(), line("kind"),
			pick("status", "intake open declined closed").or("open").must(), pick("stage", stages).or("intake"), pick("priority", levelsOf).or("normal").must(),
			of("weight", "number").or(1).must(), line("unit"), yes("restricted"), yes("inCustody"), of("courtCaseId", "courtCase"), line("otherNumbers"),
			line("referredBy"), date("referredOn"), date("openedOn").must(), date("closedOn"),
			pick("outcome", "convicted plea acquitted dismissed declined diverted settled judgmentFor judgmentAgainst granted denied transferred withdrawn other"), text("outcomeReason"),
			line("fileLocation"), of("fileHolder", "member"), text("summary")}},
	{Name: "assignment", Table: "office_assignment", Matter: true, Read: everyone, Write: legal, Sort: "to_on NULLS FIRST, from_on",
		List: []string{"member", "role", "fromOn", "toOn"}, Fields: []Field{of("member", "member").must().once(),
			pick("role", "lead second supervisor paralegal investigator advocate support").must(), date("fromOn").must(), date("toOn")}},
	{Name: "screen", Table: "office_screen", Matter: true, Read: admins, Write: admins, Sort: "created_at",
		List: []string{"member", "reason"}, Fields: []Field{of("member", "member").must().once(), text("reason").must()}},
	{Name: "participant", Table: "office_participant", Matter: true, Read: everyone, Write: everyone, Sort: "role, created_at",
		List: []string{"contact", "role", "representedBy", "notify"}, Fields: []Field{of("contact", "contact").must().once(),
			pick("role", "client defendant codefendant victim witness officer expert plaintiff petitioner respondent child parent guardian opposingParty opposingCounsel judge insurer interestedPerson other").must(),
			line("representedBy"), yes("notify"), pick("notifyBy", "phone text email mail none"), text("note")}},
	{Name: "related", Table: "office_related", Matter: true, Read: everyone, Write: legal, Sort: "created_at",
		List: []string{"otherMatter", "relation"}, Fields: []Field{of("otherMatter", "matter").must().once(),
			pick("relation", "codefendant samePerson sameIncident consolidated appealOf reopened other").must()}},
	{Name: "charge", Table: "office_charge", Matter: true, Read: everyone, Write: legal, Sort: "count_number NULLS LAST, created_at",
		List: []string{"countNumber", "statute", "description", "level", "decision", "disposition"}, Fields: []Field{of("countNumber", "integer"),
			of("defendant", "contact"), line("statute").must(), line("description").must(), pick("level", levels).must(), yes("lead"), line("referredAs"),
			date("incidentOn"), line("incidentPlace"), pick("decision", "pending accepted changed added held declined diverted").or("pending").must(),
			text("decisionReason"), date("decidedOn"), text("language"), line("finalCharge"),
			pick("disposition", "guiltyPlea guiltyVerdict notGuilty dismissed diverted amended other"), date("disposedOn"), text("sentence")}},
	{Name: "event", Table: "office_event", Matter: true, Read: everyone, Write: everyone, Sort: "starts_at",
		List: []string{"startsAt", "title", "kind", "location", "attendee", "outcome"}, Fields: []Field{line("title").must(),
			pick("kind", "hearing trial grandJury deposition mediation meeting interview visit appointment other").must(), of("startsAt", "instant").must(), of("endsAt", "instant"),
			line("location"), of("attendee", "member"), of("contact", "contact"), line("outcome"), text("note")}},
	{Name: "deadline", Table: "office_deadline", Matter: true, Read: everyone, Write: legal, Sort: "due_on",
		List: []string{"dueOn", "title", "kind", "basis", "assignee", "status"}, Fields: []Field{line("title").must(), pick("kind", limits).must(),
			date("triggerOn"), of("period", "integer"), pick("periodUnit", unitsOf), date("dueOn"), line("basis"),
			pick("status", "open met waived extended missed").or("open").must(), of("assignee", "member"), of("trace", "json").fixed()}},
	{Name: "task", Table: "office_task", Matter: true, Read: everyone, Write: everyone, Sort: "status DESC, due_on NULLS LAST",
		List: []string{"title", "kind", "assignee", "dueOn", "priority", "status", "approval"}, Fields: []Field{line("title").must(), pick("kind", jobs).or("general").must(),
			text("details"), of("assignee", "member"), date("dueOn"), pick("priority", levelsOf).or("normal").must(),
			pick("status", "open started done cancelled").or("open").must(), pick("approval", approvals).or("none").must(), text("approvalNote"),
			of("doneAt", "instant").fixed(), of("approvedBy", "member").fixed(), of("approvedAt", "instant").fixed()}},
	{Name: "motion", Table: "office_motion", Matter: true, Read: everyone, Write: legal, Sort: "filed_on NULLS FIRST, created_at",
		List: []string{"title", "filedBy", "status", "filedOn", "responseDue", "hearingOn"}, Fields: []Field{line("title").must(), pick("filedBy", "us opposing court other").must(),
			pick("status", "drafting filed answered argued granted denied withdrawn").or("drafting").must(), date("filedOn"), date("responseDue"), date("hearingOn"),
			text("ruling"), date("ruledOn"), of("assignee", "member")}},
	{Name: "document", Table: "office_document", Matter: true, Read: everyone, Write: everyone, Sort: "folder NULLS FIRST, title",
		List: []string{"title", "kind", "folder", "status", "discoverable", "version"}, Fields: []Field{line("title").must(), pick("kind", papers).must(), line("folder"),
			pick("status", "draft final").or("draft").must(), yes("workProduct"), yes("protected"), text("withheldReason"), pick("discoverable", disclose).or("undecided").must(),
			line("source"), date("receivedOn"), of("redactedFrom", "document"), of("version", "integer").fixed()}},
	{Name: "evidence", Table: "office_evidence", Matter: true, Read: everyone, Write: everyone, Sort: "tag",
		List: []string{"tag", "description", "kind", "location", "status", "discoverable"}, Fields: []Field{line("tag").must(), text("description").must(),
			pick("kind", "physical digital photo audio video labReport document property other").must(), line("source"), date("receivedOn"), line("location"),
			pick("status", "held loaned returned destroyed").or("held").must(), pick("discoverable", disclose).or("undecided").must(), date("destroyAfter"), of("owner", "contact"),
			pick("approval", approvals).or("none").must(), of("approvedBy", "member").fixed(), of("approvedAt", "instant").fixed()}},
	{Name: "production", Table: "office_production", Matter: true, Read: everyone, Write: legal, Sort: "created_at",
		List: []string{"title", "direction", "contact", "dueOn", "status", "sentOn", "acknowledgedOn"}, Fields: []Field{line("title").must(),
			pick("direction", "sent received").must().once(), of("contact", "contact"), date("requestedOn"), date("dueOn"),
			pick("status", "preparing sent acknowledged received").or("preparing").fixed(), pick("method", services), date("sentOn").fixed(), date("acknowledgedOn"), text("note")}},
	{Name: "productionItem", Table: "office_production_item", Matter: true, Read: everyone, Write: legal, Sort: "control_number NULLS LAST, created_at",
		List: []string{"production", "document", "evidence", "controlNumber"}, Fields: []Field{of("production", "production").must().once(), of("document", "document").once(),
			of("evidence", "evidence").once(), line("controlNumber").fixed(), of("version", "integer").fixed(), line("sha256").fixed()}},
	{Name: "paper", Table: "office_paper", Matter: true, Read: everyone, Write: everyone, Sort: "created_at",
		List: []string{"title", "kind", "contact", "method", "status", "servedOn"}, Fields: []Field{line("title").must(),
			pick("kind", "subpoena subpoenaDocuments summons notice letter other").must(), of("contact", "contact").must(), of("event", "event"), date("issuedOn"),
			pick("method", services), pick("status", "draft issued served failed returned withdrawn").or("draft").must(), date("servedOn"), line("servedBy"),
			of("attempts", "integer").or(0).must(), text("note")}},
	{Name: "victimService", Table: "office_victim_service", Matter: true, Read: victims, Write: victims, Sort: "provided_on DESC",
		List: []string{"contact", "service", "providedOn", "provider", "referral"}, Fields: []Field{of("contact", "contact").must(),
			pick("service", "information notification advocacy accompaniment safetyPlanning crisis shelter counseling compensationClaim transport lodging propertyReturn interpreter other").must(),
			date("providedOn").must(), line("provider"), yes("referral"), text("note")}},
	{Name: "restitution", Table: "office_restitution", Matter: true, Read: victims, Write: victims, Sort: "created_at",
		List: []string{"contact", "description", "claimed", "ordered", "paid", "status"}, Fields: []Field{of("contact", "contact").must(), of("owedBy", "contact"), line("description").must(),
			money("claimed").must(), money("ordered"), money("paid").or(0).must(), date("dueOn"),
			pick("status", "claimed requested ordered denied satisfied").or("claimed").must()}},
	{Name: "condition", Table: "office_condition", Matter: true, Read: everyone, Write: everyone, Sort: "due_on NULLS LAST",
		List: []string{"program", "contact", "requirement", "dueOn", "expiresOn", "status"}, Fields: []Field{
			pick("program", "diversion deferredProsecution bail probation protectionOrder noContact settlement other").must(), of("contact", "contact"), text("requirement").must(),
			date("dueOn"), date("expiresOn"), pick("status", "open met violated waived expired").or("open").must(), text("note")}},
	{Name: "expense", Table: "office_expense", Matter: true, Read: everyone, Write: everyone, Sort: "incurred_on DESC",
		List: []string{"incurredOn", "category", "payee", "amount", "approval", "paidOn"}, Fields: []Field{
			pick("category", "expert witness travel lodging transcript interpreter investigator copies filingFee service other").must(), line("payee").must(), text("description"),
			money("amount").must(), date("incurredOn").must(), line("funding"), pick("approval", "requested approved denied").or("requested").must(), text("approvalNote"),
			of("approvedBy", "member").fixed(), of("approvedAt", "instant").fixed(), date("paidOn")}},
	{Name: "time", Table: "office_time", Matter: true, Read: everyone, Write: everyone, Sort: "worked_on DESC, created_at DESC",
		List: []string{"workedOn", "member", "minutes", "category", "billable", "note"}, Fields: []Field{of("member", "member").must(), date("workedOn").must(),
			of("minutes", "integer").must(), pick("category", "court preparation research drafting discovery clientContact witnessContact victimContact investigation negotiation travel administration training other").must(),
			text("note"), yes("billable"), line("funding")}},
	{Name: "statistic", Table: "office_statistic", Matter: true, Read: everyone, Write: everyone, Sort: "created_at",
		List: []string{"field", "value"}, Fields: []Field{of("field", "statisticField").must().once(), line("value").must()}},

	{Name: "contact", Table: "office_contact", Read: everyone, Write: everyone, Sort: "lower(name)",
		List: []string{"name", "kind", "organization", "phone", "email", "doNotRepresent"}, Fields: []Field{pick("kind", "person organization agency").or("person").must(), line("name").must(),
			line("aliases"), line("organization"), line("email"), line("phone"), text("address"), line("language"), date("birthDate"), line("identifier"),
			yes("protected"), line("pseudonym"), yes("doNotRepresent"), text("doNotRepresentReason"), text("credibility"), text("note")}},
	{Name: "conflict", Table: "office_conflict", Read: everyone, Write: attorneys, Sort: "created_at DESC",
		List: []string{"names", "decision", "createdAt"}, Fields: []Field{of("names", "names").fixed(), of("found", "json").fixed(), of("matter", "matter").fixed(),
			pick("decision", "undecided clear waived screened declined").or("undecided").must(), text("decisionReason"), of("decidedBy", "member").fixed(), of("decidedAt", "instant").fixed()}},
	{Name: "member", Table: "office_member", Read: everyone, Write: admins, Sort: "lower(display_name)",
		List: []string{"displayName", "role", "title", "unit", "active"}, Fields: []Field{of("userId", "account").must().once(), line("displayName").must(),
			pick("role", officeRoles[Law]).must(), line("title"), line("unit"), yes("active").or(true)}},
	{Name: "template", Table: "office_template", Read: everyone, Write: legal, Sort: "lower(name)",
		List: []string{"name", "kind", "practice"}, Fields: []Field{line("name").must(), pick("kind", papers).must(), pick("practice", practices), text("body").must()}},
	{Name: "offense", Table: "office_offense", Read: everyone, Write: legal, Sort: "statute",
		List: []string{"statute", "description", "level"}, Fields: []Field{line("statute").must(), line("description").must(), pick("level", levels).must(), text("language")}},
	{Name: "step", Table: "office_step", Read: everyone, Write: admins, Sort: "stage NULLS FIRST, period",
		List: []string{"stage", "practice", "side", "makes", "title", "period", "periodUnit"}, Fields: []Field{pick("stage", stages).must(), pick("practice", practices), pick("side", sides),
			pick("makes", "task deadline").must(), line("title").must(), pick("kind", mergeOptions(jobs, limits)).must(), of("period", "integer").must(), pick("periodUnit", unitsOf).must(),
			pick("assignTo", "lead second supervisor paralegal investigator advocate support"), line("basis")}},
	{Name: "statisticField", Table: "office_statistic_field", Read: everyone, Write: admins, Sort: "lower(name)",
		List: []string{"name", "answers", "practice"}, Fields: []Field{line("name").must(), line("answers").must(), pick("practice", practices)}},
}

func mergeOptions(lists ...string) string {
	var out []string
	for _, l := range lists {
		for _, o := range strings.Fields(l) {
			if !slices.Contains(out, o) {
				out = append(out, o)
			}
		}
	}
	return strings.Join(out, " ")
}
