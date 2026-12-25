SELECT month,
  SUM(filed) AS filed,
  SUM(disposed) AS disposed,
  1.0 * SUM(disposed) / NULLIF(SUM(filed), 0) AS rate
FROM (
{{template "activity" .}}
) AS activity
WHERE month >= {{template "firstMonth"}}
GROUP BY month
ORDER BY month DESC;
