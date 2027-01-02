{
  "afterSplit": {
    "shardId-000000000000": {
      "Data": [
        "before"
      ],
      "Ended": true,
      "Children": [
        "shardId-000000000001",
        "shardId-000000000002"
      ]
    },
    "shardId-000000000001": {
      "Data": [
        "low"
      ],
      "Ended": false,
      "Children": null
    },
    "shardId-000000000002": {
      "Data": [
        "high"
      ],
      "Ended": false,
      "Children": null
    }
  },
  "merged": {
    "Data": [
      "after"
    ],
    "Ended": false,
    "Children": null
  },
  "shards": [
    {
      "ID": "shardId-000000000000",
      "Parent": "",
      "Adjacent": "",
      "Start": "0",
      "End": "340282366920938463463374607431768211455",
      "Open": false
    },
    {
      "ID": "shardId-000000000001",
      "Parent": "shardId-000000000000",
      "Adjacent": "",
      "Start": "0",
      "End": "170141183460469231731687303715884105727",
      "Open": false
    },
    {
      "ID": "shardId-000000000002",
      "Parent": "shardId-000000000000",
      "Adjacent": "",
      "Start": "170141183460469231731687303715884105728",
      "End": "340282366920938463463374607431768211455",
      "Open": false
    },
    {
      "ID": "shardId-000000000003",
      "Parent": "shardId-000000000001",
      "Adjacent": "shardId-000000000002",
      "Start": "0",
      "End": "340282366920938463463374607431768211455",
      "Open": true
    }
  ],
  "upper": {
    "Data": [
      "high"
    ],
    "Ended": true,
    "Children": [
      "shardId-000000000003"
    ]
  }
}