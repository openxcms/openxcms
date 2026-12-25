SELECT calendar_session.starts_at AS start,
  calendar_session.location AS courtroom,
  case_number.number AS caseNumber,
  hearing.purpose AS hearingType,
  upper(substr(COALESCE(hearing_outcome.outcome, 'scheduled'), 1, 1)) || substr(COALESCE(hearing_outcome.outcome, 'scheduled'), 2) AS statusLabel
{{template "hearing"}}
LEFT JOIN hearing_outcome ON hearing.hearing_id = hearing_outcome.hearing_id
LEFT JOIN case_number ON court_case.case_id = case_number.case_id
WHERE court_date(calendar_session.starts_at) >= court_date(court_now())
  AND court_date(calendar_session.starts_at) < date(court_date(court_now()), '+14 days')
  AND hearing_outcome.outcome IS NOT 'vacated'
ORDER BY start, caseNumber;
