SELECT month,
  practice,
  COUNT(*) AS filed,
  COUNT(*) - COUNT(disposed_at) AS pending,
  COUNT(disposed_at) AS disposed,
  1.0 * COUNT(disposed_at) / COUNT(*) AS rate
FROM (
  SELECT substr(court_date({{template "filed"}}), 1, 7) AS month,
    {{.Practice}} AS practice,
    case_event.occurred_at AS disposed_at
  FROM court_case
  JOIN case_type_version ON court_case.case_type_version_id = case_type_version.case_type_version_id
  LEFT JOIN filing ON court_case.filing_id = filing.filing_id
  LEFT JOIN {{template "disposition"}}
  WHERE julianday({{template "filed"}}) <= julianday(court_now())
) AS cohort
WHERE month >= {{template "firstMonth"}}
GROUP BY month, practice
ORDER BY month DESC, practice;
