SELECT case_number.number AS caseNumber,
  case_caption.caption AS caption,
  {{.Practice}} AS practice,
  json_extract(case_type_version.definition, '$.caseType.title') AS caseType,
  app_user.display_name AS judge,
  court_date({{template "filed"}}) AS filed
FROM court_case
JOIN case_type_version ON court_case.case_type_version_id = case_type_version.case_type_version_id
LEFT JOIN filing ON court_case.filing_id = filing.filing_id
LEFT JOIN case_number ON court_case.case_id = case_number.case_id
{{template "caption"}}
{{template "judge"}}
WHERE julianday({{template "filed"}}) >= julianday(court_now(), '-1 year')
  AND julianday({{template "filed"}}) <= julianday(court_now())
ORDER BY filed DESC, caseNumber;
