[
  {
    "ActionId": "5fad4794-4dd8-4a1a-b1a3-1e77464ae3d3",
    "ActionThreshold": {
      "ActionThresholdType": "PERCENTAGE",
      "ActionThresholdValue": 90
    },
    "ActionType": "APPLY_IAM_POLICY",
    "ApprovalModel": "MANUAL",
    "BudgetName": "it-budget-account-actions",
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
  }
]