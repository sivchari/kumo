{
  "AccountId": "000000000000",
  "BudgetName": "it-budget-iam-action",
  "NewAction": {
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
  "OldAction": {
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
  "ResultMetadata": {}
}