{
  "1 empty": [],
  "2 registered twice": [
    "10.0.0.1 port=80 zone= healthy",
    "10.0.0.2 port=8080 zone=all healthy"
  ],
  "3 asked": [
    "10.0.0.2 port=8080 zone=all healthy",
    "10.0.0.2 port=9 zone= unused Target.NotRegistered: The target is not registered with the target group.",
    "10.0.0.3 port=80 zone= unused Target.NotRegistered: The target is not registered with the target group."
  ],
  "4 one deregistered": [
    "10.0.0.2 port=8080 zone=all healthy"
  ],
  "5 same ID twice": [
    "10.0.0.2 port=8080 zone=all healthy",
    "10.0.0.2 port=80 zone= healthy",
    "10.0.0.1 port=80 zone= healthy"
  ],
  "6 one port deregistered": [
    "10.0.0.2 port=80 zone= healthy",
    "10.0.0.1 port=80 zone= healthy"
  ],
  "7 group out of use": [
    "10.0.0.2 port=80 zone= unused Target.NotInUse: The target group is not used by any load balancer.",
    "10.0.0.1 port=80 zone= unused Target.NotInUse: The target group is not used by any load balancer."
  ]
}