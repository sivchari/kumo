{
  "filter of an empty table": "ValidationException: Invalid FilterExpression: Syntax error; token: \"extra\", near: \":v extra\"",
  "key condition": "ValidationException: Invalid KeyConditionExpression: Syntax error; token: \"sk\", near: \":v sk =\"",
  "projection a b": "ValidationException: Invalid ProjectionExpression: Syntax error; token: \"b\", near: \"a b\"",
  "projection a,": "ValidationException: Invalid ProjectionExpression: Syntax error; token: \"\u003cEOF\u003e\", near: \",\"",
  "projection a, b.c[0]": "ok",
  "projection a,,b": "ValidationException: Invalid ProjectionExpression: Syntax error; token: \",\", near: \",,b\"",
  "projection a[x]": "ValidationException: Invalid ProjectionExpression: Syntax error; token: \"a[x]\", near: \"a[x]\""
}