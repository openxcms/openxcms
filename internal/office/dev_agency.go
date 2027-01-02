package office

// seedAgency makes the sample supervision agency's setup and three cases.
// The instrument, standards, guide, and phases are made up for the sample.
func seedAgency(add func(kind, matter, values string) string, day func(int) string, at func(day, hour int) string) {
	supervisor, officer, manager, client := DevPeople[8].ID, DevPeople[9].ID, DevPeople[10].ID, DevPeople[11].ID
	tool := add("instrument", "", `{"name":"Example needs screen (fictional)","version":"1","reassessAfter":180,
		"questions":"Prior supervision ended early [attitudes]: never=0, once=1, more than once=2\nWork or school now [employment]: full time=0, part time=1, none=2\nSubstance use in the last six months [substanceUse]: none=0, some=2, often=3\nSpends time with people in trouble [associates]: rarely=0, sometimes=1, often=2\nA steady place to live [housing]: yes=0, no=2",
		"levels":"minimum: 0-3\nmedium: 4-6\nmaximum: 7-11"}`)
	for _, v := range []string{`{"level":"minimum","kind":"office","count":1,"period":90}`, `{"level":"medium","kind":"office","count":1,"period":30}`, `{"level":"medium","kind":"home","count":1,"period":90}`,
		`{"level":"maximum","kind":"office","count":2,"period":30}`, `{"level":"maximum","kind":"home","count":1,"period":30}`, `{"level":"maximum","kind":"collateral","count":1,"period":60}`} {
		add("standard", "", v)
	}
	for _, v := range []string{`{"kind":"incentive","action":"Praise in open court"}`, `{"kind":"incentive","action":"Later curfew for a week"}`, `{"kind":"sanction","severity":"minor","action":"Spoken warning"}`,
		`{"kind":"sanction","severity":"moderate","action":"Community service, 8 hours"}`, `{"kind":"adjustment","severity":"moderate","action":"Review the treatment plan with the provider"}`, `{"kind":"sanction","severity":"serious","action":"Report to the court"}`} {
		add("guide", "", v)
	}
	first := add("phaseRule", "", `{"name":"Phase 1: Settle","practice":"treatmentCourt","position":1,"minimumDays":60,"soberDays":14,"criteria":"Attends treatment and every hearing"}`)
	add("phaseRule", "", `{"name":"Phase 2: Stabilize","practice":"treatmentCourt","position":2,"minimumDays":90,"soberDays":30,"criteria":"Has a steady place to live"}`)
	add("phaseRule", "", `{"name":"Phase 3: Go on","practice":"treatmentCourt","position":3,"minimumDays":90,"soberDays":90}`)
	add("step", "", `{"stage":"intake","makes":"task","title":"Go over the conditions with the person","kind":"review","period":2,"periodUnit":"courtDays","assignTo":"lead"}`)
	add("step", "", `{"stage":"assessment","makes":"task","title":"Complete the first assessment","kind":"report","period":30,"periodUnit":"days","assignTo":"lead"}`)
	add("statisticField", "", `{"name":"Language at home","answers":"English, Spanish, Other"}`)
	add("template", "", `{"name":"Progress report","kind":"courtReport","body":"# PROGRESS REPORT\n\n{{people.client}} ({{matter.number}})\nLevel: {{matter.level}}\n\nTerms:\n{{terms}}\n\nConditions:\n{{requirements}}\n\nContacts:\n{{contactsMade}}\n\nDrug tests:\n{{tests}}\n\nPrograms:\n{{programs}}\n\nViolations:\n{{violations}}\n\nResponses:\n{{responses}}\n\nStill owed: {{owed}}\n\n{{ask.Recommendation}}\n\n{{today}}\n{{me.name}}, {{office.name}}"}`)
	add("template", "", `{"name":"Appointment letter","kind":"correspondence","body":"{{office.name}}\n{{today}}\n\n{{contact.name}}\n{{contact.address}}\n\nYou have an appointment on {{ask.Date and time}} at {{ask.Place}}.\n\n{{me.name}}"}`)

	provider := add("contact", "", `{"kind":"organization","name":"Fictional Recovery Center","phone":"555-0190"}`)
	person := add("contact", "", `{"name":"Casey Ambrose","phone":"555-0161","birthDate":"1993-07-19"}`)
	m := add("matter", "", `{"title":"Casey Ambrose","client":"`+person+`","practice":"probation","stage":"intake","testGroup":"Blue","safety":"Large dog in the yard. Call before a home visit.","openedOn":"`+day(-70)+`"}`)
	add("assignment", m, `{"member":"`+officer+`","role":"lead"}`)
	add("clientAccess", m, `{"userId":"`+client+`"}`)
	add("place", m, `{"kind":"home","address":"48 Fictional Court, Apt 2","fromOn":"`+day(-70)+`","verifiedBy":"visit"}`)
	term := add("term", m, `{"program":"probation","authority":"court","courtNumber":"CR-2026-0911 (fictional)","offenses":"Petty theft","startsOn":"`+day(-70)+`","period":24,"periodUnit":"months","governing":true}`)
	add("adjustment", m, `{"term":"`+term+`","kind":"credit","fromOn":"`+day(-70)+`","days":12,"basis":"Days in jail before the sentence"}`)
	hours := add("requirement", m, `{"term":"`+term+`","requirement":"Complete 40 hours of community service","kind":"communityService","hours":40,"dueOn":"`+day(120)+`"}`)
	add("requirement", m, `{"term":"`+term+`","requirement":"Report to the officer as told","kind":"reporting"}`)
	add("requirement", m, `{"term":"`+term+`","requirement":"Take drug tests when asked","kind":"testing","special":true}`)
	add("serviceHours", m, `{"requirement":"`+hours+`","workedOn":"`+day(-20)+`","site":"Fictional Food Bank","hours":6,"verifiedBy":"Site leader"}`)
	add("assessment", m, `{"instrument":"`+tool+`","purpose":"initial","assessedOn":"`+day(-60)+`","answers":[1,1,1,1,0]}`)
	add("goal", m, `{"need":"employment","goal":"Find full-time work","steps":"Finish the résumé; visit the job center twice","strengths":"Good references","readiness":"acting","targetOn":"`+day(45)+`"}`)
	add("visit", m, `{"kind":"office","happenedAt":"`+at(-40, 10)+`","member":"`+officer+`","need":"employment","note":"Went over the job search."}`)
	add("drugTest", m, `{"collectedOn":"`+day(-14)+`","result":"negative"}`)
	add("violation", m, `{"kind":"technical","occurredOn":"`+day(-5)+`","description":"Did not come to an office appointment","severity":"minor"}`)
	add("event", m, `{"title":"Office appointment","kind":"appointment","startsAt":"`+at(3, 11)+`","location":"Room 210","attendee":"`+officer+`","shared":true}`)
	add("obligation", m, `{"kind":"fee","description":"Supervision fee","amount":24000,"installment":2000,"dueOn":"`+day(30)+`"}`)

	other := add("contact", "", `{"name":"Imogen Tate","phone":"555-0162"}`)
	c := add("matter", "", `{"title":"Imogen Tate","client":"`+other+`","practice":"treatmentCourt","stage":"active","testGroup":"Blue","openedOn":"`+day(-90)+`"}`)
	add("assignment", c, `{"member":"`+manager+`","role":"lead"}`)
	add("assignment", c, `{"member":"`+supervisor+`","role":"supervisor"}`)
	add("consent", c, `{"provider":"`+provider+`","recipient":"agency","purpose":"To follow progress in the program","information":"Attendance and progress","signedOn":"`+day(-90)+`","expiresOn":"`+day(275)+`"}`)
	add("referral", c, `{"service":"substanceUse","provider":"`+provider+`","referredOn":"`+day(-90)+`","startedOn":"`+day(-80)+`","status":"enrolled","attended":22,"missed":1}`)
	add("phase", c, `{"phase":"`+first+`","startedOn":"`+day(-90)+`"}`)
	add("drugTest", c, `{"collectedOn":"`+day(-50)+`","result":"positive","substances":"Cocaine","confirmation":"confirmed"}`)
	add("drugTest", c, `{"collectedOn":"`+day(-7)+`","result":"negative","reason":"random"}`)
	add("response", c, `{"kind":"incentive","behavior":"Four weeks of full attendance","action":"Praise in open court","givenOn":"`+day(-8)+`","givenBy":"court"}`)
	add("staffing", c, `{"heldOn":"`+day(-8)+`","attended":true,"progress":"Attends every session.","recommendation":"Move to phase 2","nextOn":"`+day(6)+`"}`)

	last := add("contact", "", `{"name":"Desmond Vale"}`)
	p := add("matter", "", `{"title":"Desmond Vale","client":"`+last+`","practice":"pretrial","stage":"referral","status":"intake","inCustody":true}`)
	add("assignment", p, `{"member":"`+officer+`","role":"lead"}`)
	add("investigation", p, `{"kind":"pretrialReport","requestedBy":"Fictional Superior Court","requestedOn":"`+day(0)+`","dueOn":"`+day(1)+`","assignee":"`+officer+`"}`)
}
