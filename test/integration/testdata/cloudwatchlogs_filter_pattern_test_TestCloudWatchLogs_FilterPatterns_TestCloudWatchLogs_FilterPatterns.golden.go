{
  "\" \"": [
    "[ERROR 400] BAD REQUEST",
    "[ERROR 419] MISSING ARGUMENTS",
    "[ERROR 500] INTERNAL SERVER ERROR",
    "[SUCCESS 200] AUTHORIZED REQUEST",
    "{\"eventType\":\"UpdateTrail\",\"sourceIPAddress\":\"111.111.111.111\",\"arrayKey\":[\"value\"],\"SomeObject\":null}",
    "{\"eventType\":\"CreateTrail\",\"latency\":75,\"cluster.name\":\"c\"}",
    "127.0.0.1 Prod frank [10/Oct/2000:13:25:15 -0700] \"GET /index.html HTTP/1.0\" 404 1534"
  ],
  "\"INTERNAL SERVER ERROR\"": [
    "[ERROR 500] INTERNAL SERVER ERROR"
  ],
  "%AUTHORIZED%": [
    "[SUCCESS 200] AUTHORIZED REQUEST"
  ],
  "1025 characters": "InvalidParameterException: 1 validation error detected: Value at 'filterPattern' failed to satisfy constraint: Member must have length less than or equal to 1024",
  "?BAD ?AUTHORIZED": [
    "[ERROR 400] BAD REQUEST",
    "[SUCCESS 200] AUTHORIZED REQUEST"
  ],
  "ERR*": "InvalidParameterException: Invalid filter pattern: Invalid character(s) in term '*'",
  "ERROR": [
    "[ERROR 400] BAD REQUEST",
    "[ERROR 419] MISSING ARGUMENTS",
    "[ERROR 500] INTERNAL SERVER ERROR"
  ],
  "ERROR -ARGUMENTS": [
    "[ERROR 400] BAD REQUEST",
    "[ERROR 500] INTERNAL SERVER ERROR"
  ],
  "[..., status_code = 404 || status_code = 410, bytes \u003e 1000]": [
    "127.0.0.1 Prod frank [10/Oct/2000:13:25:15 -0700] \"GET /index.html HTTP/1.0\" 404 1534"
  ],
  "[a, a]": "InvalidParameterException: Invalid filter pattern: Duplicate field 'a'",
  "[ip, user, username, timestamp, request = *.html*, status_code = 4*, bytes]": [
    "127.0.0.1 Prod frank [10/Oct/2000:13:25:15 -0700] \"GET /index.html HTTP/1.0\" 404 1534"
  ],
  "error": [],
  "{ $.SomeObject IS NULL }": [
    "{\"eventType\":\"UpdateTrail\",\"sourceIPAddress\":\"111.111.111.111\",\"arrayKey\":[\"value\"],\"SomeObject\":null}"
  ],
  "{ $.SomeObject NOT EXISTS }": [
    "{\"eventType\":\"CreateTrail\",\"latency\":75,\"cluster.name\":\"c\"}"
  ],
  "{ $.arrayKey[*] = %val.{2}% || $.['cluster.name'] = \"c\" }": [
    "{\"eventType\":\"UpdateTrail\",\"sourceIPAddress\":\"111.111.111.111\",\"arrayKey\":[\"value\"],\"SomeObject\":null}",
    "{\"eventType\":\"CreateTrail\",\"latency\":75,\"cluster.name\":\"c\"}"
  ],
  "{ $.eventType = \"UpdateTrail\" }": [
    "{\"eventType\":\"UpdateTrail\",\"sourceIPAddress\":\"111.111.111.111\",\"arrayKey\":[\"value\"],\"SomeObject\":null}"
  ],
  "{ $.eventType = *Trail \u0026\u0026 $.latency \u003e= 75 }": [
    "{\"eventType\":\"CreateTrail\",\"latency\":75,\"cluster.name\":\"c\"}"
  ],
  "{ $.eventType = }": "InvalidParameterException: Invalid filter pattern",
  "{ $.sourceIPAddress != 123.123.* }": [
    "{\"eventType\":\"UpdateTrail\",\"sourceIPAddress\":\"111.111.111.111\",\"arrayKey\":[\"value\"],\"SomeObject\":null}"
  ]
}