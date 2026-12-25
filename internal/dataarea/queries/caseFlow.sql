SELECT month,
  practice,
  SUM(filed) AS filed,
  SUM(disposed) AS disposed,
  SUM(filed) - SUM(disposed) AS net,
  1.0 * SUM(disposed) / NULLIF(SUM(filed), 0) AS rate
FROM (
{{template "activity" .}}
) AS activity
WHERE month >= {{template "firstMonth"}}
GROUP BY month, practice
ORDER BY month DESC, practice;
