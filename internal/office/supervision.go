package office

import (
	"slices"
	"strings"
)

// An office is one of two types. A law office is a firm, a prosecutor's or
// a defender's office. A supervision office is an agency that supervises
// people: probation, parole, pretrial services, diversion, and specialty
// courts (ADR 0060). They share the service, the database, and most kinds of
// record; each has some of its own.
const (
	Law         = "law"
	Supervision = "supervision"
)

const (
	programs  = "pretrial probation parole postRelease diversion treatmentCourt juvenileProbation other"
	supLevels = "unassigned administrative minimum medium maximum intensive"
	supStages = "referral intake assessment active violation warrant discharge closed"
	supTeam   = "lead second supervisor caseManager support"
	needs     = "attitudes associates substanceUse family employment education leisure housing mentalHealth health transportation finances other"
	visits    = "office home field phone video electronic collateral court jail"
	advice    = "release releaseConditions detain probation custody admit deny other"
	supJobs   = "general investigation verification referral report review filing other"
	supLimits = "report review expiration notice hearing response other"
	supPapers = "order correspondence report statement courtReport certificate plan photo memo other"
)

var caseworkers = []string{"admin", "supervisor", "officer", "caseManager"}

// officeRoles are the roles each type of office has.
var officeRoles = map[string]string{
	Law:         "admin attorney paralegal investigator advocate staff",
	Supervision: "admin supervisor officer caseManager staff",
}

// supervised is a kind of record of one supervised person's case that the
// agency's caseworkers keep.
func supervised(name, table, sort, list string, fields ...Field) *Kind {
	return &Kind{Name: name, Table: table, Matter: true, Read: caseworkers, Write: caseworkers, Sort: sort, List: strings.Fields(list), Fields: fields}
}

// ruled is a kind of record a supervision agency sets up for itself.
func ruled(name, table, sort, list string, fields ...Field) *Kind {
	return &Kind{Name: name, Table: table, Read: everyone, Write: []string{"admin", "supervisor"}, Sort: sort, List: strings.Fields(list), Fields: fields}
}

// supervisionKinds are the kinds only a supervision office has, and its own
// form of the shared kinds whose fields differ.
var supervisionKinds = []*Kind{
	{Name: "matter", Table: "office_matter", Read: everyone, Write: legal, Sort: "opened_on DESC, number DESC",
		List: strings.Fields("number title practice level stage status openedOn"), Fields: []Field{
			line("number").fixed(), line("title").must(), of("client", "contact").must().once(), pick("practice", programs).must(),
			pick("status", "intake open absconded closed").or("open").must(), pick("stage", supStages).or("intake"), pick("level", supLevels).or("unassigned").must(),
			pick("priority", levelsOf).or("normal").must(), of("weight", "number").or(1).must(), line("unit"), yes("restricted"), yes("inCustody"), line("testGroup"), text("safety"),
			of("courtCaseId", "courtCase"), line("otherNumbers"), line("referredBy"), date("referredOn"), date("openedOn").must(), date("closedOn"),
			pick("outcome", "successful earlyDischarge unsuccessful revoked absconded transferred dismissed deceased other"), text("outcomeReason"), text("summary")}},
	{Name: "assignment", Table: "office_assignment", Matter: true, Read: everyone, Write: legal, Sort: "to_on NULLS FIRST, from_on",
		List: strings.Fields("member role fromOn toOn"), Fields: []Field{of("member", "member").must().once(), pick("role", supTeam).must(), date("fromOn").must(), date("toOn")}},
	{Name: "participant", Table: "office_participant", Matter: true, Read: everyone, Write: everyone, Sort: "role, created_at",
		List: strings.Fields("contact role representedBy notify"), Fields: []Field{of("contact", "contact").must().once(),
			pick("role", "client victim family parent guardian associate noContact employer sponsor counsel provider judge interestedPerson other").must(),
			line("representedBy"), yes("notify"), pick("notifyBy", "phone text email mail none"), text("note")}},
	{Name: "event", Table: "office_event", Matter: true, Read: everyone, Write: everyone, Sort: "starts_at",
		List: strings.Fields("startsAt title kind location attendee outcome shared"), Fields: []Field{line("title").must(),
			pick("kind", "hearing meeting interview visit appointment other").must(), of("startsAt", "instant").must(), of("endsAt", "instant"),
			line("location"), of("attendee", "member"), of("contact", "contact"), yes("shared"), line("outcome"), text("note")}},
	{Name: "deadline", Table: "office_deadline", Matter: true, Read: everyone, Write: legal, Sort: "due_on",
		List: strings.Fields("dueOn title kind basis assignee status"), Fields: []Field{line("title").must(), pick("kind", supLimits).must(),
			date("triggerOn"), of("period", "integer"), pick("periodUnit", unitsOf), date("dueOn"), line("basis"),
			pick("status", "open met waived extended missed").or("open").must(), of("assignee", "member"), of("trace", "json").fixed()}},
	{Name: "task", Table: "office_task", Matter: true, Read: everyone, Write: everyone, Sort: "status DESC, due_on NULLS LAST",
		List: strings.Fields("title kind assignee dueOn priority status approval"), Fields: []Field{line("title").must(), pick("kind", supJobs).or("general").must(),
			text("details"), of("assignee", "member"), date("dueOn"), pick("priority", levelsOf).or("normal").must(),
			pick("status", "open started done cancelled").or("open").must(), pick("approval", approvals).or("none").must(), text("approvalNote"),
			of("doneAt", "instant").fixed(), of("approvedBy", "member").fixed(), of("approvedAt", "instant").fixed()}},
	{Name: "document", Table: "office_document", Matter: true, Read: everyone, Write: everyone, Sort: "folder NULLS FIRST, title",
		List: strings.Fields("title kind folder status version"), Fields: []Field{line("title").must(), pick("kind", supPapers).must(), line("folder"),
			pick("status", "draft final").or("draft").must(), yes("protected"), line("source"), date("receivedOn"), of("redactedFrom", "document"), of("version", "integer").fixed()}},
	{Name: "contact", Table: "office_contact", Read: everyone, Write: everyone, Sort: "lower(name)",
		List: strings.Fields("name kind organization phone email"), Fields: []Field{pick("kind", "person organization agency").or("person").must(), line("name").must(),
			line("aliases"), line("organization"), line("email"), line("phone"), text("address"), line("language"), date("birthDate"), line("identifier"),
			yes("protected"), line("pseudonym"), text("note")}},
	{Name: "member", Table: "office_member", Read: everyone, Write: admins, Sort: "lower(display_name)",
		List: strings.Fields("displayName role title unit active"), Fields: []Field{of("userId", "account").must().once(), line("displayName").must(),
			pick("role", officeRoles[Supervision]).must(), line("title"), line("unit"), yes("active").or(true)}},
	{Name: "template", Table: "office_template", Read: everyone, Write: legal, Sort: "lower(name)",
		List: strings.Fields("name kind practice"), Fields: []Field{line("name").must(), pick("kind", supPapers).must(), pick("practice", programs), text("body").must()}},
	{Name: "step", Table: "office_step", Read: everyone, Write: []string{"admin", "supervisor"}, Sort: "stage NULLS FIRST, period",
		List: strings.Fields("stage practice makes title period periodUnit"), Fields: []Field{pick("stage", supStages).must(), pick("practice", programs),
			pick("makes", "task deadline").must(), line("title").must(), pick("kind", mergeOptions(supJobs, supLimits)).must(), of("period", "integer").must(), pick("periodUnit", unitsOf).must(),
			pick("assignTo", supTeam), line("basis")}},
	{Name: "statisticField", Table: "office_statistic_field", Read: everyone, Write: []string{"admin", "supervisor"}, Sort: "lower(name)",
		List: strings.Fields("name answers practice"), Fields: []Field{line("name").must(), line("answers").must(), pick("practice", programs)}},

	supervised("term", "office_term", "governing DESC, starts_on", "program authority courtNumber startsOn endsOn status",
		pick("program", programs).must(), pick("authority", "court board agency otherState").or("court").must(), line("courtNumber"), line("judge"), text("offenses"), date("orderedOn"),
		date("startsOn").must(), of("period", "integer"), pick("periodUnit", "days months years"), yes("governing"),
		pick("status", "pending active tolled completed revoked terminated transferred").or("active").must(), date("endedOn"),
		of("tolledDays", "integer").fixed(), of("creditDays", "integer").fixed(), date("endsOn").fixed()),
	supervised("adjustment", "office_adjustment", "from_on", "term kind fromOn toOn days basis",
		of("term", "term").must().once(), pick("kind", "tolled credit extended reduced").must(), date("fromOn").must(), date("toOn"), of("days", "integer"), text("basis").must()),
	supervised("requirement", "office_requirement", "status, due_on NULLS LAST, created_at", "requirement kind term dueOn status",
		text("requirement").must(), pick("kind", "reporting noContact stayAway curfew treatment testing communityService payment employment education travel weapons monitoring residence other").must(),
		of("term", "term"), yes("special"), of("hours", "number"), date("startsOn"), date("dueOn"),
		pick("status", "open met violated waived expired").or("open").must(), text("note")),
	supervised("assessment", "office_assessment", "assessed_on DESC, created_at DESC", "assessedOn instrument purpose score level overrideLevel approval nextOn",
		of("instrument", "instrument").must().once(), pick("purpose", "screening pretrial initial reassessment exit").must(), date("assessedOn").must(), of("answers", "answers").must().once(),
		of("score", "integer").fixed(), pick("level", supLevels).fixed(), line("needs").fixed(), date("nextOn"),
		pick("overrideLevel", supLevels), text("overrideReason"), pick("approval", approvals).or("none").must(), of("approvedBy", "member").fixed(), of("approvedAt", "instant").fixed()),
	supervised("goal", "office_goal", "status, target_on NULLS LAST", "need goal steps targetOn status",
		pick("need", needs).must(), text("goal").must(), text("steps"), text("strengths"), pick("readiness", "notReady thinking preparing acting keeping"), date("targetOn"),
		pick("status", "open met changed dropped").or("open").must()),
	supervised("visit", "office_visit", "happened_at DESC", "happenedAt kind result member note",
		pick("kind", visits).must(), pick("result", "completed missed attempted excused").or("completed").must(), of("happenedAt", "instant").must(), of("member", "member"),
		of("contact", "contact"), of("minutes", "integer"), line("location"), pick("need", needs), text("note"), of("checkIn", "json").fixed()),
	supervised("drugTest", "office_drug_test", "collected_on DESC, created_at DESC", "collectedOn kind reason result substances confirmation",
		date("collectedOn").must(), pick("kind", "urine oral breath sweat hair blood").or("urine").must(), pick("reason", "random scheduled suspicion admission").or("scheduled").must(),
		pick("result", "scheduled negative positive dilute refused missed admitted invalid excused").or("scheduled").must(), line("substances"),
		pick("confirmation", "none pending confirmed notConfirmed").or("none").must(), line("lab"), line("observedBy"), text("note")),
	supervised("consent", "office_consent", "signed_on DESC", "provider recipient purpose signedOn expiresOn revokedOn",
		of("provider", "contact").must(), pick("recipient", "agency court team prosecution defense family other").must(), text("purpose").must(), text("information").must(),
		date("signedOn").must(), date("expiresOn").must(), date("revokedOn")),
	supervised("referral", "office_referral", "referred_on DESC", "service provider referredOn status attended missed endedOn",
		pick("service", "substanceUse mentalHealth cognitive domesticViolence employment education housing parenting medical peer transportation other").must(), of("provider", "contact").must(),
		of("requirement", "requirement"), date("referredOn").must(), date("startedOn"), date("endedOn"), of("attended", "integer").or(0).must(), of("missed", "integer").or(0).must(),
		pick("status", "referred waitlisted enrolled completed discharged refused").or("referred").must(), text("note")),
	supervised("serviceHours", "office_service_hours", "worked_on DESC", "workedOn requirement site hours verifiedBy",
		of("requirement", "requirement").must(), date("workedOn").must(), line("site").must(), of("hours", "number").must(), line("verifiedBy")),
	supervised("violation", "office_violation", "occurred_on DESC", "occurredOn kind severity description status disposition",
		pick("kind", "technical newOffense absconding failureToAppear other").must(), of("requirement", "requirement"), date("occurredOn").must(), text("description").must(),
		pick("severity", "minor moderate serious").or("minor").must(), pick("status", "alleged admitted substantiated unfounded").or("alleged").must(),
		pick("disposition", "pending handled reported revoked dismissed").or("pending").must(), date("reportedOn")),
	supervised("response", "office_response", "given_on DESC, created_at DESC", "givenOn kind behavior action givenBy jailDays",
		pick("kind", "incentive sanction adjustment").must(), line("behavior").must(), line("action").must(), of("violation", "violation"), date("givenOn").must(),
		pick("givenBy", "officer court team board").or("officer").must(), of("jailDays", "integer").or(0).must(), text("note")),
	supervised("phase", "office_phase", "started_on DESC, created_at DESC", "phase startedOn endedOn overrideReason",
		of("phase", "phaseRule").must().once(), date("startedOn").must().once(), date("endedOn").fixed(), text("overrideReason").once()),
	supervised("staffing", "office_staffing", "held_on DESC", "heldOn progress recommendation decision nextOn",
		date("heldOn").must(), yes("attended"), text("progress"), text("recommendation"), text("decision"), date("nextOn")),
	supervised("monitor", "office_monitor", "installed_on DESC NULLS FIRST", "kind deviceNumber vendor installedOn removedOn status",
		pick("kind", "gps alcohol curfew phone other").must(), line("deviceNumber"), line("vendor"), text("schedule"), date("installedOn"), date("removedOn"),
		pick("status", "ordered active removed lost").or("ordered").must()),
	supervised("alert", "office_alert", "happened_at DESC", "happenedAt monitor kind resolution note",
		of("monitor", "monitor").must().once(), of("happenedAt", "instant").must(), pick("kind", "zone curfew tamper battery alcohol noSignal other").must(),
		pick("resolution", "open cleared equipment violation").or("open").must(), text("note")),
	supervised("obligation", "office_obligation", "due_on NULLS LAST, created_at", "kind description amount paid waived dueOn",
		pick("kind", "fee fine restitution cost testing monitoring").must(), line("description").must(), of("payee", "contact"), money("amount").must(), money("installment"), date("dueOn"),
		money("waived").or(0).must(), text("waivedReason"), money("paid").fixed()),
	supervised("payment", "office_payment", "paid_on DESC, receipt DESC", "receipt paidOn obligation amount method voidedOn",
		of("obligation", "obligation").must().once(), date("paidOn").must().once(), money("amount").must().once(), pick("method", "cash check moneyOrder paidElsewhere withheld").must().once(),
		of("receipt", "integer").fixed(), date("voidedOn").fixed(), text("voidReason")),
	supervised("investigation", "office_investigation", "requested_on DESC", "kind requestedOn dueOn assignee status recommendation decision",
		pick("kind", "pretrialReport presentence releasePlan homePlan diversionScreening eligibility other").must(), line("requestedBy"), date("requestedOn").must(), date("dueOn"), of("assignee", "member"),
		pick("status", "requested working submitted decided withdrawn").or("requested").must(), pick("recommendation", advice), text("recommendationText"), date("submittedOn"),
		pick("decision", advice), date("decidedOn")),
	supervised("transfer", "office_transfer", "requested_on DESC", "direction kind jurisdiction requestedOn replyDue status",
		pick("direction", "out in").must().once(), pick("kind", "interstate intercounty").must(), line("jurisdiction").must(), date("requestedOn").must(), date("replyDue"),
		pick("status", "requested accepted rejected completed withdrawn").or("requested").must(), date("repliedOn"), text("reason")),
	supervised("warrant", "office_warrant", "requested_on DESC", "kind number requestedOn issuedOn status clearedOn",
		pick("kind", "arrest bench parole detainer").must(), line("number"), date("requestedOn").must(), date("issuedOn"), text("reason").must(),
		pick("status", "requested active served recalled").or("requested").must(), date("clearedOn")),
	supervised("place", "office_place", "to_on NULLS FIRST, from_on DESC", "kind name address fromOn toOn verifiedOn",
		pick("kind", "home work school").must(), line("name"), text("address"), date("fromOn").must(), date("toOn"), date("verifiedOn"), pick("verifiedBy", "visit document phone other"), text("note")),
	{Name: "clientAccess", Table: "office_client_access", Matter: true, Read: caseworkers, Write: caseworkers, Sort: "created_at", List: strings.Fields("userId active"),
		Fields: []Field{of("userId", "account").must().once(), yes("active").or(true)}},

	ruled("instrument", "office_instrument", "lower(name)", "name version reassessAfter active",
		line("name").must(), line("version"), text("questions").must(), text("levels").must(), of("reassessAfter", "integer"), yes("active").or(true)),
	ruled("standard", "office_standard", "level, kind", "level practice kind count period",
		pick("level", supLevels).must(), pick("practice", programs), pick("kind", visits).must(), of("count", "integer").or(1).must(), of("period", "integer").must()),
	ruled("guide", "office_guide", "kind, severity NULLS FIRST", "kind severity level action",
		pick("kind", "incentive sanction adjustment").must(), pick("severity", "minor moderate serious"), pick("level", supLevels), line("action").must()),
	ruled("phaseRule", "office_phase_rule", "practice NULLS FIRST, position", "position name practice minimumDays soberDays",
		line("name").must(), pick("practice", programs), of("position", "integer").must(), of("minimumDays", "integer").or(0).must(), of("soberDays", "integer").or(0).must(), text("criteria")),
}

// KindsOf are the kinds each type of office has, in the page's order. A
// supervision office shares these with a law office unchanged.
var KindsOf = map[string][]*Kind{Law: Kinds, Supervision: func() []*Kind {
	out := slices.Clone(supervisionKinds)
	for _, k := range Kinds {
		if slices.Contains([]string{"screen", "related", "motion", "paper", "victimService", "expense", "time", "statistic"}, k.Name) {
			out = append(out, k)
		}
	}
	return out
}()}

func (q *request) kinds() []*Kind { return KindsOf[q.me.Type] }

// kindOf is a kind of record as this office has it, or nil.
func (q *request) kindOf(name string) *Kind {
	for _, k := range q.kinds() {
		if k.Name == name {
			return k
		}
	}
	return nil
}
