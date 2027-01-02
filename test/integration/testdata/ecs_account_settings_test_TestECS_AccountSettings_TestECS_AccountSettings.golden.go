{
  "1 none put": [
    "awsvpcTrunking=disabled of arn:aws:iam::000000000000:root"
  ],
  "2 default": [
    "awsvpcTrunking=enabled of arn:aws:iam::000000000000:root"
  ],
  "2 default, put by the principal": [],
  "3 another principal": [
    "awsvpcTrunking=enabled of arn:aws:iam::000000000000:user/other"
  ],
  "3 filtered by another value": [],
  "3 overridden": [
    "awsvpcTrunking=disabled of arn:aws:iam::000000000000:root"
  ],
  "3 overridden, put by the principal": [
    "awsvpcTrunking=disabled of arn:aws:iam::000000000000:root"
  ],
  "4 after delete": [
    "awsvpcTrunking=enabled of arn:aws:iam::000000000000:root"
  ],
  "4 deleted": "disabled",
  "5 insights of a new cluster": "enhanced",
  "6 pages of all settings": [
    [
      "awsvpcTrunking",
      "containerInsights",
      "containerInstanceLongArnFormat",
      "defaultLogDriverMode",
      "dualStackIPv6"
    ],
    [
      "fargateEventWindows",
      "fargateFIPSMode",
      "fargateTaskRetirementWaitPeriod",
      "guardDutyActivate",
      "serviceLongArnFormat"
    ],
    [
      "tagResourceAuthorization",
      "taskLongArnFormat"
    ]
  ],
  "7 read-only setting": "InvalidParameterException",
  "7 unknown setting": "InvalidParameterException",
  "7 value of another setting": "InvalidParameterException"
}