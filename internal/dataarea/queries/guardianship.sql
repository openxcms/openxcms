SELECT case_number.number AS caseNumber,
  case_caption.caption AS caption,
  {{template "status"}} AS status,
  calendar_session.starts_at AS nextHearing,
  hearing.purpose AS nextHearingType
FROM court_case
JOIN case_type_version ON court_case.case_type_version_id = case_type_version.case_type_version_id
LEFT JOIN filing ON court_case.filing_id = filing.filing_id
LEFT JOIN case_number ON court_case.case_id = case_number.case_id
{{template "caption"}}
LEFT JOIN hearing ON court_case.case_id = hearing.case_id
  AND hearing.hearing_id = (SELECT h.hearing_id FROM hearing AS h JOIN calendar_session AS s ON h.session_id = s.session_id
    WHERE h.case_id = court_case.case_id
      AND h.hearing_id NOT IN (SELECT hearing_outcome.hearing_id FROM hearing_outcome)
      AND julianday(s.starts_at) >= julianday(court_now())
    ORDER BY julianday(s.starts_at), h.hearing_id LIMIT 1)
LEFT JOIN calendar_session ON hearing.session_id = calendar_session.session_id
WHERE case_type_version.practice_area = 'guardianship_conservatorship'
  AND julianday({{template "filed"}}) <= julianday(court_now())
  AND {{template "active"}}
ORDER BY nextHearing IS NULL, nextHearing, caseNumber;
