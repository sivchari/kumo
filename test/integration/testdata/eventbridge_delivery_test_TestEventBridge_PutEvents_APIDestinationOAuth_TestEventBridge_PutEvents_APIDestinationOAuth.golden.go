{
  "invocation": {
    "Method": "POST",
    "Header": {
      "Authorization": "Bearer issued-token",
      "X-Connection": "connection-header",
      "X-Shared": "connection",
      "X-Target": "target"
    },
    "Query": "from=connection",
    "Body": "{\"apiVersion\":\"2\",\"order\":\"o-1\"}"
  },
  "token": {
    "Method": "POST",
    "Header": {
      "Content-Type": "application/x-www-form-urlencoded",
      "X-Token-Header": "token-header"
    },
    "Query": "audience=orders\u0026tenant=1",
    "Body": "client_id=client\u0026client_secret=client+secret\u0026grant_type=client_credentials\u0026scope=read+write"
  }
}