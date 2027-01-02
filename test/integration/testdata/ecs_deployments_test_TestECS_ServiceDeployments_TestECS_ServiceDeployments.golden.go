{
  "1 create response": {
    "controller": "ECS",
    "events": [],
    "rollout": "IN_PROGRESS"
  },
  "2 created": {
    "controller": "ECS",
    "events": [
      "(service web) has reached a steady state.",
      "(service web) (deployment ecs-svc/*) deployment completed.",
      "(service web) has started 2 tasks: (task *) (task *)."
    ],
    "rollout": "COMPLETED"
  },
  "3 scaled in": {
    "controller": "ECS",
    "events": [
      "(service web) has reached a steady state.",
      "(service web) has stopped 1 running tasks: (task *).",
      "(service web) has reached a steady state.",
      "(service web) (deployment ecs-svc/*) deployment completed.",
      "(service web) has started 2 tasks: (task *) (task *)."
    ],
    "rollout": "COMPLETED"
  },
  "4 redeployed": {
    "controller": "ECS",
    "events": [
      "(service web) has reached a steady state.",
      "(service web) (deployment ecs-svc/*) deployment completed.",
      "(service web) has started 1 tasks: (task *).",
      "(service web) has stopped 1 running tasks: (task *).",
      "(service web) has reached a steady state.",
      "(service web) has stopped 1 running tasks: (task *).",
      "(service web) has reached a steady state.",
      "(service web) (deployment ecs-svc/*) deployment completed.",
      "(service web) has started 2 tasks: (task *) (task *)."
    ],
    "rollout": "COMPLETED"
  },
  "5 history": {
    "created after an hour": 0,
    "created an hour ago": 0,
    "created within an hour": 2,
    "failures": 1,
    "newest first, targeting the primary deployment": true,
    "sourced from the one before": true,
    "statuses": [
      "SUCCESSFUL",
      "SUCCESSFUL"
    ],
    "stopped ones": 0
  },
  "6 pages": [
    true,
    true,
    true
  ],
  "7 history of the next service of the name": 1,
  "8 unknown service": "ServiceNotFoundException"
}