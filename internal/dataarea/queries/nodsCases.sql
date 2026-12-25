SELECT case_number.number AS caseNumber,
  {{.Type "category"}} AS category,
  {{.Type "type"}} AS caseType,
  {{.Status}} AS status,
  {{template "firstFiled"}} AS filed,
  (SELECT court_date(e.occurred_at) FROM case_event AS e WHERE e.case_id = court_case.case_id AND e.from_state IS NOT e.to_state
    AND {{.Decision "e.event_code"}} ORDER BY e.revision LIMIT 1) AS decisionDate,
  CASE WHEN court_case.state IN {{template "terminal"}} THEN {{template "changed" .}} END AS closedDate
{{template "national"}}
ORDER BY julianday({{template "filed"}}), court_case.case_id;
