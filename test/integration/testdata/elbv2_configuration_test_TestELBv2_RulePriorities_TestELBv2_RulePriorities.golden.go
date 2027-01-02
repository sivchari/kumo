{
  "1 create": [
    "ok",
    "ok",
    "ok"
  ],
  "2 priority in use": "PriorityInUse",
  "3 out of range": [
    "ValidationError",
    "ValidationError",
    "ok"
  ],
  "4 onto another rule": "PriorityInUse",
  "5 order after the refusals": [
    "10 /a",
    "20 /b",
    "30 /c",
    "50000 /d",
    "default "
  ],
  "6 swap": "ok",
  "7 order after the swap": [
    "10 /b",
    "20 /a",
    "30 /c",
    "50000 /d",
    "default "
  ],
  "8 default rule": [
    "OperationNotPermitted",
    "OperationNotPermitted",
    "OperationNotPermitted"
  ],
  "9 default rule tags": [
    {
      "Key": "role",
      "Value": "fallback"
    }
  ]
}