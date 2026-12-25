SELECT case_number.number AS caseNumber,
  json_extract(case_type_version.definition, '$.caseType.title') AS localType,
  {{.Type "csp"}} AS caseType,
  {{.Status}} AS status,
  {{template "changed" .}} AS statusDate
{{template "national"}}
ORDER BY julianday({{template "filed"}}), court_case.case_id;
