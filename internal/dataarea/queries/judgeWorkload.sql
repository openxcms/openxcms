SELECT judge,
  SUM(active) AS active,
  SUM(filed) AS filed,
  SUM(disposed) AS disposed,
  1.0 * SUM(disposed) / NULLIF(SUM(filed), 0) AS clearance,
  SUM(hearings) AS hearings30
FROM (
  SELECT COALESCE(app_user.display_name, 'Unassigned') AS judge,
    {{template "active"}} AS active,
    julianday({{template "filed"}}) >= julianday(court_now(), '-1 year') AS filed,
    COALESCE(julianday(case_event.occurred_at) >= julianday(court_now(), '-1 year'), 0) AS disposed,
    (SELECT COUNT(*) FROM hearing JOIN calendar_session ON hearing.session_id = calendar_session.session_id
      WHERE hearing.case_id = court_case.case_id
        AND hearing.hearing_id NOT IN (SELECT hearing_outcome.hearing_id FROM hearing_outcome)
        AND julianday(calendar_session.starts_at) >= julianday(court_now())
        AND julianday(calendar_session.starts_at) < julianday(court_now(), '+30 days')) AS hearings
  FROM court_case
  JOIN case_type_version ON court_case.case_type_version_id = case_type_version.case_type_version_id
  LEFT JOIN filing ON court_case.filing_id = filing.filing_id
  LEFT JOIN {{template "disposition"}}
  {{template "judge"}}
  WHERE julianday({{template "filed"}}) <= julianday(court_now())
) AS workload
GROUP BY judge
ORDER BY active DESC, judge;
