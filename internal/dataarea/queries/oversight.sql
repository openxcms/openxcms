SELECT case_number.number AS caseNumber,
  {{.Duty "type"}} AS reportType,
  {{.Duty "due"}} AS element,
  deadline.due AS due,
  max(0, CAST(julianday(court_date(court_now())) - julianday(deadline.due) AS INTEGER)) AS daysLate
FROM deadline
JOIN court_case ON deadline.case_id = court_case.case_id
JOIN court ON court_case.court_id = court.court_id
JOIN case_type_version ON court_case.case_type_version_id = case_type_version.case_type_version_id
{{template "number"}}
WHERE deadline.status NOT IN ('satisfied', 'superseded')
  AND deadline.rule IN ({{.Rules}})
  AND case_type_version.practice_area = 'guardianship_conservatorship'
  AND {{.Mapped}}
ORDER BY due, deadline.deadline_id;
