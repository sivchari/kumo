{
  "1 active": [
    [
      "-a:2",
      "-a:3",
      "-a:4",
      "-a:5"
    ],
    [
      "-a:6",
      "-a:7",
      "-a:8",
      "-a:9"
    ],
    [
      "-a:10",
      "-a:11"
    ]
  ],
  "10 inactive after delete": [
    []
  ],
  "11 deregister what is being deleted": "ClientException",
  "12 delete without a revision": "InvalidParameterException",
  "13 next revision": 12,
  "2 newest first": [
    [
      "-a:11",
      "-a:10",
      "-a:9",
      "-a:8"
    ],
    [
      "-a:7",
      "-a:6",
      "-a:5",
      "-a:4"
    ],
    [
      "-a:3",
      "-a:2"
    ]
  ],
  "3 inactive": [
    [
      "-a:1"
    ]
  ],
  "4 part of a family name": [
    []
  ],
  "5 families": [
    "-a",
    "-b"
  ],
  "6 active families": [
    "-a"
  ],
  "7 inactive families": [
    "-b"
  ],
  "8 delete": {
    "-a:1": "DELETE_IN_PROGRESS",
    "-a:2": "The specified task definition is still in ACTIVE status. Please deregister the target and try again.",
    "-a:99": "MISSING"
  },
  "9 being deleted": [
    [
      "-a:1"
    ]
  ]
}