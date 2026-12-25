SELECT case_number.number AS caseNumber,
  case_caption.caption AS caption,
  {{.Practice}} AS practice,
  court_date({{template "filed"}}) AS filed,
  court_date(case_event.occurred_at) AS disposed,
  CAST(julianday(case_event.occurred_at) - julianday({{template "filed"}}) AS INTEGER) AS days
FROM court_case
JOIN case_type_version ON court_case.case_type_version_id = case_type_version.case_type_version_id
JOIN {{template "disposition"}}
LEFT JOIN filing ON court_case.filing_id = filing.filing_id
LEFT JOIN case_number ON court_case.case_id = case_number.case_id
{{template "caption"}}
WHERE julianday(case_event.occurred_at) >= julianday(court_now(), '-1 year')
  AND julianday(case_event.occurred_at) <= julianday(court_now())
ORDER BY disposed DESC, caseNumber;
