[
  {
    "ActionHistoryDetails": {
      "Action": {
        "ActionId": "45aea4b5-c52c-43c2-b854-d41d3a5623c1",
        "ActionThreshold": {
          "ActionThresholdType": "ABSOLUTE_VALUE",
          "ActionThresholdValue": 50
        },
        "ActionType": "APPLY_IAM_POLICY",
        "ApprovalModel": "MANUAL",
        "BudgetName": "it-budget-iam-action",
        "Definition": {
          "BlockServiceActionDefinition": null,
          "IamActionDefinition": {
            "PolicyArn": "arn:aws:iam::000000000000:policy/it-budget-action-deny",
            "Groups": null,
            "Roles": [
              "it-budget-action-target"
            ],
            "Users": null
          },
          "ScpActionDefinition": null,
          "SsmActionDefinition": null
        },
        "ExecutionRoleArn": "arn:aws:iam::000000000000:role/it-budget-action-executor",
        "NotificationType": "ACTUAL",
        "Status": "STANDBY",
        "Subscribers": [
          {
            "Address": "ops@example.com",
            "SubscriptionType": "EMAIL"
          }
        ]
      },
      "Message": "Budget action reached status STANDBY"
    },
    "EventType": "SYSTEM",
    "Status": "STANDBY",
    "Timestamp": "2026-12-22T09:14:50Z"
  },
  {
    "ActionHistoryDetails": {
      "Action": {
        "ActionId": "45aea4b5-c52c-43c2-b854-d41d3a5623c1",
        "ActionThreshold": {
          "ActionThresholdType": "ABSOLUTE_VALUE",
          "ActionThresholdValue": 50
        },
        "ActionType": "APPLY_IAM_POLICY",
        "ApprovalModel": "MANUAL",
        "BudgetName": "it-budget-iam-action",
        "Definition": {
          "BlockServiceActionDefinition": null,
          "IamActionDefinition": {
            "PolicyArn": "arn:aws:iam::000000000000:policy/it-budget-action-deny",
            "Groups": null,
            "Roles": [
              "it-budget-action-target"
            ],
            "Users": null
          },
          "ScpActionDefinition": null,
          "SsmActionDefinition": null
        },
        "ExecutionRoleArn": "arn:aws:iam::000000000000:role/it-budget-action-executor",
        "NotificationType": "ACTUAL",
        "Status": "RESET_IN_PROGRESS",
        "Subscribers": [
          {
            "Address": "ops@example.com",
            "SubscriptionType": "EMAIL"
          }
        ]
      },
      "Message": "Budget action execution requested: RESET_BUDGET_ACTION"
    },
    "EventType": "EXECUTE_ACTION",
    "Status": "RESET_IN_PROGRESS",
    "Timestamp": "2026-12-22T09:14:50Z"
  },
  {
    "ActionHistoryDetails": {
      "Action": {
        "ActionId": "45aea4b5-c52c-43c2-b854-d41d3a5623c1",
        "ActionThreshold": {
          "ActionThresholdType": "ABSOLUTE_VALUE",
          "ActionThresholdValue": 50
        },
        "ActionType": "APPLY_IAM_POLICY",
        "ApprovalModel": "MANUAL",
        "BudgetName": "it-budget-iam-action",
        "Definition": {
          "BlockServiceActionDefinition": null,
          "IamActionDefinition": {
            "PolicyArn": "arn:aws:iam::000000000000:policy/it-budget-action-deny",
            "Groups": null,
            "Roles": [
              "it-budget-action-target"
            ],
            "Users": null
          },
          "ScpActionDefinition": null,
          "SsmActionDefinition": null
        },
        "ExecutionRoleArn": "arn:aws:iam::000000000000:role/it-budget-action-executor",
        "NotificationType": "ACTUAL",
        "Status": "REVERSE_SUCCESS",
        "Subscribers": [
          {
            "Address": "ops@example.com",
            "SubscriptionType": "EMAIL"
          }
        ]
      },
      "Message": "Budget action reached status REVERSE_SUCCESS"
    },
    "EventType": "SYSTEM",
    "Status": "REVERSE_SUCCESS",
    "Timestamp": "2026-12-22T09:14:50Z"
  },
  {
    "ActionHistoryDetails": {
      "Action": {
        "ActionId": "45aea4b5-c52c-43c2-b854-d41d3a5623c1",
        "ActionThreshold": {
          "ActionThresholdType": "ABSOLUTE_VALUE",
          "ActionThresholdValue": 50
        },
        "ActionType": "APPLY_IAM_POLICY",
        "ApprovalModel": "MANUAL",
        "BudgetName": "it-budget-iam-action",
        "Definition": {
          "BlockServiceActionDefinition": null,
          "IamActionDefinition": {
            "PolicyArn": "arn:aws:iam::000000000000:policy/it-budget-action-deny",
            "Groups": null,
            "Roles": [
              "it-budget-action-target"
            ],
            "Users": null
          },
          "ScpActionDefinition": null,
          "SsmActionDefinition": null
        },
        "ExecutionRoleArn": "arn:aws:iam::000000000000:role/it-budget-action-executor",
        "NotificationType": "ACTUAL",
        "Status": "REVERSE_IN_PROGRESS",
        "Subscribers": [
          {
            "Address": "ops@example.com",
            "SubscriptionType": "EMAIL"
          }
        ]
      },
      "Message": "Budget action execution requested: REVERSE_BUDGET_ACTION"
    },
    "EventType": "EXECUTE_ACTION",
    "Status": "REVERSE_IN_PROGRESS",
    "Timestamp": "2026-12-22T09:14:50Z"
  },
  {
    "ActionHistoryDetails": {
      "Action": {
        "ActionId": "45aea4b5-c52c-43c2-b854-d41d3a5623c1",
        "ActionThreshold": {
          "ActionThresholdType": "ABSOLUTE_VALUE",
          "ActionThresholdValue": 50
        },
        "ActionType": "APPLY_IAM_POLICY",
        "ApprovalModel": "MANUAL",
        "BudgetName": "it-budget-iam-action",
        "Definition": {
          "BlockServiceActionDefinition": null,
          "IamActionDefinition": {
            "PolicyArn": "arn:aws:iam::000000000000:policy/it-budget-action-deny",
            "Groups": null,
            "Roles": [
              "it-budget-action-target"
            ],
            "Users": null
          },
          "ScpActionDefinition": null,
          "SsmActionDefinition": null
        },
        "ExecutionRoleArn": "arn:aws:iam::000000000000:role/it-budget-action-executor",
        "NotificationType": "ACTUAL",
        "Status": "EXECUTION_SUCCESS",
        "Subscribers": [
          {
            "Address": "ops@example.com",
            "SubscriptionType": "EMAIL"
          }
        ]
      },
      "Message": "Budget action reached status EXECUTION_SUCCESS"
    },
    "EventType": "SYSTEM",
    "Status": "EXECUTION_SUCCESS",
    "Timestamp": "2026-12-22T09:14:50Z"
  },
  {
    "ActionHistoryDetails": {
      "Action": {
        "ActionId": "45aea4b5-c52c-43c2-b854-d41d3a5623c1",
        "ActionThreshold": {
          "ActionThresholdType": "ABSOLUTE_VALUE",
          "ActionThresholdValue": 50
        },
        "ActionType": "APPLY_IAM_POLICY",
        "ApprovalModel": "MANUAL",
        "BudgetName": "it-budget-iam-action",
        "Definition": {
          "BlockServiceActionDefinition": null,
          "IamActionDefinition": {
            "PolicyArn": "arn:aws:iam::000000000000:policy/it-budget-action-deny",
            "Groups": null,
            "Roles": [
              "it-budget-action-target"
            ],
            "Users": null
          },
          "ScpActionDefinition": null,
          "SsmActionDefinition": null
        },
        "ExecutionRoleArn": "arn:aws:iam::000000000000:role/it-budget-action-executor",
        "NotificationType": "ACTUAL",
        "Status": "EXECUTION_IN_PROGRESS",
        "Subscribers": [
          {
            "Address": "ops@example.com",
            "SubscriptionType": "EMAIL"
          }
        ]
      },
      "Message": "Budget action execution requested: APPROVE_BUDGET_ACTION"
    },
    "EventType": "EXECUTE_ACTION",
    "Status": "EXECUTION_IN_PROGRESS",
    "Timestamp": "2026-12-22T09:14:50Z"
  },
  {
    "ActionHistoryDetails": {
      "Action": {
        "ActionId": "45aea4b5-c52c-43c2-b854-d41d3a5623c1",
        "ActionThreshold": {
          "ActionThresholdType": "ABSOLUTE_VALUE",
          "ActionThresholdValue": 50
        },
        "ActionType": "APPLY_IAM_POLICY",
        "ApprovalModel": "MANUAL",
        "BudgetName": "it-budget-iam-action",
        "Definition": {
          "BlockServiceActionDefinition": null,
          "IamActionDefinition": {
            "PolicyArn": "arn:aws:iam::000000000000:policy/it-budget-action-deny",
            "Groups": null,
            "Roles": [
              "it-budget-action-target"
            ],
            "Users": null
          },
          "ScpActionDefinition": null,
          "SsmActionDefinition": null
        },
        "ExecutionRoleArn": "arn:aws:iam::000000000000:role/it-budget-action-executor",
        "NotificationType": "ACTUAL",
        "Status": "STANDBY",
        "Subscribers": [
          {
            "Address": "ops@example.com",
            "SubscriptionType": "EMAIL"
          }
        ]
      },
      "Message": "Budget action updated"
    },
    "EventType": "UPDATE_ACTION",
    "Status": "STANDBY",
    "Timestamp": "2026-12-22T09:14:50Z"
  },
  {
    "ActionHistoryDetails": {
      "Action": {
        "ActionId": "45aea4b5-c52c-43c2-b854-d41d3a5623c1",
        "ActionThreshold": {
          "ActionThresholdType": "PERCENTAGE",
          "ActionThresholdValue": 90
        },
        "ActionType": "APPLY_IAM_POLICY",
        "ApprovalModel": "MANUAL",
        "BudgetName": "it-budget-iam-action",
        "Definition": {
          "BlockServiceActionDefinition": null,
          "IamActionDefinition": {
            "PolicyArn": "arn:aws:iam::000000000000:policy/it-budget-action-deny",
            "Groups": null,
            "Roles": [
              "it-budget-action-target"
            ],
            "Users": null
          },
          "ScpActionDefinition": null,
          "SsmActionDefinition": null
        },
        "ExecutionRoleArn": "arn:aws:iam::000000000000:role/it-budget-action-executor",
        "NotificationType": "ACTUAL",
        "Status": "STANDBY",
        "Subscribers": [
          {
            "Address": "ops@example.com",
            "SubscriptionType": "EMAIL"
          }
        ]
      },
      "Message": "Budget action created"
    },
    "EventType": "CREATE_ACTION",
    "Status": "STANDBY",
    "Timestamp": "2026-12-22T09:14:50Z"
  }
]