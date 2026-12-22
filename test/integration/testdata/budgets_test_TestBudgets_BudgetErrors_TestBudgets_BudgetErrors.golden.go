[
  {
    "Name": "duplicate name",
    "Code": "DuplicateRecordException",
    "Message": "Budget it-budget-errors already exists"
  },
  {
    "Name": "colon in name",
    "Code": "InvalidParameterException",
    "Message": "BudgetName must not contain \":\" or \"\\\" or the substring \"/action/\""
  },
  {
    "Name": "other account",
    "Code": "AccessDeniedException",
    "Message": "You are not authorized to use this operation with the given parameters."
  },
  {
    "Name": "no limit",
    "Code": "InvalidParameterException",
    "Message": "BudgetLimit, PlannedBudgetLimits or AutoAdjustData is required for COST budgets"
  },
  {
    "Name": "both kinds of limit",
    "Code": "InvalidParameterException",
    "Message": "Only one of BudgetLimit, PlannedBudgetLimits and AutoAdjustData can be specified"
  },
  {
    "Name": "filter expression and cost filters",
    "Code": "InvalidParameterException",
    "Message": "FilterExpression and Metrics cannot be combined with CostFilters and CostTypes"
  },
  {
    "Name": "two metrics",
    "Code": "InvalidParameterException",
    "Message": "At most 1 Metrics value can be specified"
  },
  {
    "Name": "custom without period",
    "Code": "InvalidParameterException",
    "Message": "TimePeriod Start and End are required for CUSTOM budgets"
  },
  {
    "Name": "update missing",
    "Code": "NotFoundException",
    "Message": "Budget it-budget-missing not found"
  },
  {
    "Name": "delete missing",
    "Code": "NotFoundException",
    "Message": "Budget it-budget-missing not found"
  },
  {
    "Name": "invalid token",
    "Code": "InvalidNextTokenException",
    "Message": "The pagination token is invalid"
  },
  {
    "Name": "page size",
    "Code": "InvalidParameterException",
    "Message": "MaxResults must be between 1 and 1000"
  }
]