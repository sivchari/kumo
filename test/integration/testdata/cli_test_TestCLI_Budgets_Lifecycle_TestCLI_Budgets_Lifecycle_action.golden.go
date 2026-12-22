{
  "AccountId": "000000000000",
  "Action": {
    "ActionId": "17f9b662-2c92-4cad-ac99-b05cedc927b1",
    "ActionThreshold": {
      "ActionThresholdType": "PERCENTAGE",
      "ActionThresholdValue": 90
    },
    "ActionType": "APPLY_IAM_POLICY",
    "ApprovalModel": "MANUAL",
    "BudgetName": "test-cli-budget",
    "Definition": {
      "BlockServiceActionDefinition": null,
      "IamActionDefinition": {
        "Groups": null,
        "PolicyArn": "arn:aws:iam::000000000000:policy/it-budget-action-deny",
        "Roles": [
          "test-cli-budget-role"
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
  "BudgetName": "test-cli-budget",
  "ResultMetadata": {}
}