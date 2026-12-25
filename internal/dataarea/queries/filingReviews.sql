SELECT case_number.number AS caseNumber,
  {{.Packet}} AS reportType,
  filing.review AS stage,
  app_user.display_name AS owner,
  court_date(filing.received_at) AS received,
  CAST(julianday(court_date(court_now())) - julianday(court_date(filing.received_at)) AS INTEGER) AS ageDays
FROM filing
JOIN court_case ON filing.case_id = court_case.case_id
JOIN court ON court_case.court_id = court.court_id
JOIN case_type_version ON court_case.case_type_version_id = case_type_version.case_type_version_id
{{template "number"}}
LEFT JOIN app_user ON filing.assignee = app_user.user_id
WHERE filing.status = 'received'
  AND filing.filing_id IS NOT court_case.filing_id
  AND filing.review IN ('pending', 'questioned', 'recommended')
  AND filing.packet_code IN ({{.Packets}})
  AND case_type_version.practice_area = 'guardianship_conservatorship'
  AND {{.Mapped}}
ORDER BY received, filing.filing_id;
