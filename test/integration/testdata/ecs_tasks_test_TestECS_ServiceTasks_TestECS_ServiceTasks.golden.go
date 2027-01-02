{
  "1 created": {
    "cluster": 2,
    "service": "desired=2 running=2 pending=0 deployments=1 running=2",
    "tasks": [
      "10.62.1.4 in 10.62.1.0/24 RUNNING group=service:web new=true container=10.62.1.4",
      "10.62.2.4 in 10.62.2.0/24 RUNNING group=service:web new=true container=10.62.2.4"
    ]
  },
  "2 scaled out": {
    "cluster": 3,
    "service": "desired=3 running=3 pending=0 deployments=1 running=3",
    "tasks": [
      "10.62.1.4 in 10.62.1.0/24 RUNNING group=service:web new=false container=10.62.1.4",
      "10.62.1.5 in 10.62.1.0/24 RUNNING group=service:web new=true container=10.62.1.5",
      "10.62.2.4 in 10.62.2.0/24 RUNNING group=service:web new=false container=10.62.2.4"
    ]
  },
  "3 scaled in": {
    "cluster": 1,
    "service": "desired=1 running=1 pending=0 deployments=1 running=1",
    "tasks": [
      "10.62.1.4 in 10.62.1.0/24 RUNNING group=service:web new=false container=10.62.1.4"
    ]
  },
  "4 after stopping the task": {
    "cluster": 1,
    "service": "desired=1 running=1 pending=0 deployments=1 running=1",
    "tasks": [
      "10.62.1.4 in 10.62.1.0/24 RUNNING group=service:web new=true container=10.62.1.4"
    ]
  },
  "5 forced": {
    "cluster": 1,
    "service": "desired=1 running=1 pending=0 deployments=1 running=1",
    "tasks": [
      "10.62.1.4 in 10.62.1.0/24 RUNNING group=service:web new=true container=10.62.1.4"
    ]
  },
  "6 delete while scaled up": "InvalidParameterException",
  "7 scaled to zero": {
    "cluster": 0,
    "service": "desired=0 running=0 pending=0 deployments=1 running=0",
    "tasks": null
  },
  "8 stopped tasks": 5,
  "deployments": {
    "an ECS one": true,
    "forcing changes it": true,
    "scaling keeps it": true
  }
}