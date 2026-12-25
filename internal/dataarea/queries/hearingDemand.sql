SELECT date(court_date(court_now()), '+' || (7 * CAST((julianday(court_date(calendar_session.starts_at)) - julianday(court_date(court_now()))) / 7 AS INTEGER)) || ' days') AS startDate,
  {{.Practice}} AS practice,
  COUNT(*) AS scheduled,
  COUNT(DISTINCT hearing.case_id) AS cases
{{template "hearing"}}
JOIN case_type_version ON court_case.case_type_version_id = case_type_version.case_type_version_id
LEFT JOIN hearing_outcome ON hearing.hearing_id = hearing_outcome.hearing_id
WHERE hearing_outcome.outcome IS NULL
  AND court_date(calendar_session.starts_at) >= court_date(court_now())
  AND court_date(calendar_session.starts_at) < date(court_date(court_now()), '+42 days')
GROUP BY startDate, practice
ORDER BY startDate, practice;
