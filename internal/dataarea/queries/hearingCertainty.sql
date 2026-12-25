SELECT calendar_session.starts_at AS start,
  case_number.number AS caseNumber,
  hearing.purpose AS hearingType,
  calendar_session.location AS courtroom,
  upper(substr(hearing_outcome.outcome, 1, 1)) || substr(hearing_outcome.outcome, 2) AS statusLabel
{{template "hearing"}}
JOIN hearing_outcome ON hearing.hearing_id = hearing_outcome.hearing_id
LEFT JOIN case_number ON court_case.case_id = case_number.case_id
WHERE hearing_outcome.outcome IN ('continued', 'vacated')
  AND julianday(calendar_session.starts_at) >= julianday(court_now(), '-90 days')
  AND julianday(calendar_session.starts_at) < julianday(court_now())
ORDER BY start DESC, caseNumber;
