SELECT substr(court_date(calendar_session.starts_at), 1, 7) AS month,
  {{.Practice}} AS practice,
  SUM(hearing_outcome.outcome IN ('held', 'decided')) AS held,
  SUM(hearing_outcome.outcome = 'continued') AS continued,
  SUM(hearing_outcome.outcome = 'vacated') AS vacated,
  1.0 * SUM(hearing_outcome.outcome IN ('held', 'decided')) / COUNT(*) AS certainty
{{template "hearing"}}
JOIN case_type_version ON court_case.case_type_version_id = case_type_version.case_type_version_id
JOIN hearing_outcome ON hearing.hearing_id = hearing_outcome.hearing_id
WHERE month >= {{template "firstMonth"}}
  AND julianday(calendar_session.starts_at) <= julianday(court_now())
GROUP BY month, practice
ORDER BY month DESC, practice;
