{
  "Zone": "us-east-1b",
  "ZoneID": "use1-az2",
  "Refused": {
    "disagreeing": {
      "Code": "InvalidParameterCombination",
      "Message": "The availability zone us-east-1a is not the zone with the ID use1-az2"
    },
    "unknown_id": {
      "Code": "InvalidParameterValue",
      "Message": "Value (use1-az9) for parameter availabilityZoneId is invalid. Subnets can currently only be created in the following availability zones: use1-az1, use1-az2, use1-az3, use1-az4, use1-az5, use1-az6."
    },
    "unknown_name": {
      "Code": "InvalidParameterValue",
      "Message": "Value (us-east-1z) for parameter availabilityZone is invalid. Subnets can currently only be created in the following availability zones: us-east-1a, us-east-1b, us-east-1c, us-east-1d, us-east-1e, us-east-1f."
    }
  }
}