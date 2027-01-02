{
  "fields": [
    {
      "EventMessage": "10.0.0.2 404 0 /missing",
      "EventNumber": 2,
      "ExtractedValues": {
        "$3": "0",
        "$4": "/missing",
        "$ip": "10.0.0.2",
        "$status": "404"
      }
    }
  ],
  "json": [
    {
      "EventMessage": "{\"level\":\"error\",\"tries\":[1,2]}",
      "EventNumber": 1,
      "ExtractedValues": {
        "$.level": "error",
        "$.tries[0]": "1",
        "$.tries[1]": "2"
      }
    }
  ],
  "none": [],
  "terms": [
    {
      "EventMessage": "ERROR disk",
      "EventNumber": 2,
      "ExtractedValues": {}
    }
  ]
}