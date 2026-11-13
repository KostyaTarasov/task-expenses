SELECT occurred_on, kind, NULLIF(choice, '') AS choice, count(*) AS events
FROM anonymous_product_events
GROUP BY occurred_on, kind, choice
ORDER BY occurred_on DESC, kind, choice;
