SELECT case_number.number AS caseNumber,
  case_caption.caption AS caption,
  {{.Practice}} AS practice,
  {{template "status"}} AS status,
  court_date({{template "filed"}}) AS filed,
  CAST(julianday(court_now()) - julianday({{template "filed"}}) AS INTEGER) AS ageDays
FROM court_case
JOIN case_type_version ON court_case.case_type_version_id = case_type_version.case_type_version_id
LEFT JOIN filing ON court_case.filing_id = filing.filing_id
LEFT JOIN case_number ON court_case.case_id = case_number.case_id
{{template "caption"}}
WHERE julianday({{template "filed"}}) <= julianday(court_now())
  AND {{template "active"}}
ORDER BY filed DESC, caseNumber;
