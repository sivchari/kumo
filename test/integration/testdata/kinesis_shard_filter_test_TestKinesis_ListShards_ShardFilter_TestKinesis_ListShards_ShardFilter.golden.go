{
  "AFTER_SHARD_ID": [
    [
      "shardId-000000000001",
      "shardId-000000000002"
    ]
  ],
  "AFTER_SHARD_ID behind ExclusiveStartShardId": [
    [
      "shardId-000000000002"
    ]
  ],
  "AFTER_SHARD_ID in pages": [
    [
      "shardId-000000000001"
    ],
    [
      "shardId-000000000002"
    ]
  ],
  "AT_LATEST": [
    [
      "shardId-000000000000",
      "shardId-000000000001",
      "shardId-000000000002"
    ]
  ],
  "AT_TIMESTAMP after creation": [
    [
      "shardId-000000000000",
      "shardId-000000000001",
      "shardId-000000000002"
    ]
  ],
  "AT_TIMESTAMP before stream": [
    [
      "shardId-000000000000",
      "shardId-000000000001",
      "shardId-000000000002"
    ]
  ],
  "AT_TRIM_HORIZON": [
    [
      "shardId-000000000000",
      "shardId-000000000001",
      "shardId-000000000002"
    ]
  ],
  "FROM_TIMESTAMP before stream": [
    [
      "shardId-000000000000",
      "shardId-000000000001",
      "shardId-000000000002"
    ]
  ],
  "FROM_TRIM_HORIZON": [
    [
      "shardId-000000000000",
      "shardId-000000000001",
      "shardId-000000000002"
    ]
  ],
  "refusal shard out of pattern": {
    "Code": "InvalidArgumentException",
    "Message": "A valid ShardFilter ShardId goes with AFTER_SHARD_ID only"
  },
  "refusal unknown type": {
    "Code": "InvalidArgumentException",
    "Message": "Invalid ShardFilter Type"
  },
  "refusal unused shard": {
    "Code": "InvalidArgumentException",
    "Message": "A valid ShardFilter ShardId goes with AFTER_SHARD_ID only"
  },
  "refusal unused timestamp": {
    "Code": "InvalidArgumentException",
    "Message": "A ShardFilter Timestamp goes with AT_TIMESTAMP and FROM_TIMESTAMP only"
  },
  "refusal without shard": {
    "Code": "InvalidArgumentException",
    "Message": "A valid ShardFilter ShardId goes with AFTER_SHARD_ID only"
  },
  "refusal without timestamp": {
    "Code": "InvalidArgumentException",
    "Message": "A ShardFilter Timestamp goes with AT_TIMESTAMP and FROM_TIMESTAMP only"
  }
}