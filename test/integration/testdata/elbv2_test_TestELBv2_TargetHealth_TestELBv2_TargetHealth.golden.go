{
  "1 empty": [],
  "2 registered twice": [
    "10.0.0.1 port=80 zone= healthy",
    "10.0.0.2 port=8080 zone=all healthy"
  ],
  "3 asked": [
    "10.0.0.2 port=8080 zone=all healthy",
    "10.0.0.2 port=9 zone= unused",
    "10.0.0.3 port=80 zone= unused"
  ],
  "4 one deregistered": [
    "10.0.0.2 port=8080 zone=all healthy"
  ]
}