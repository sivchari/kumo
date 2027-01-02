{
  "kept": {
    "Arn": "arn:aws:route53resolver:us-east-1:000000000000:resolver-rule/rslvr-rr-5bbc5600",
    "CreationTime": "2027-01-02T07:22:23Z",
    "CreatorRequestId": "resolver-update-rule-6578485840565909469",
    "DelegationRecord": null,
    "DomainName": "update.example.com",
    "Id": "rslvr-rr-5bbc5600",
    "ModificationTime": "2027-01-02T07:22:23Z",
    "Name": "after",
    "OwnerId": "000000000000",
    "ResolverEndpointId": "rslvr-OU-45bd195f",
    "RuleType": "FORWARD",
    "ShareStatus": "NOT_SHARED",
    "Status": "COMPLETE",
    "StatusMessage": null,
    "TargetIps": [
      {
        "Ip": "10.0.0.9",
        "Ipv6": null,
        "Port": 5353,
        "Protocol": "Do53",
        "ServerNameIndication": null
      }
    ]
  },
  "refusals": {
    "inbound_endpoint": {
      "Status": 400,
      "Code": "InvalidRequestException"
    },
    "name": {
      "Status": 400,
      "Code": "InvalidParameterException"
    },
    "no_targets": {
      "Status": 400,
      "Code": "InvalidParameterException"
    },
    "system_targets": {
      "Status": 400,
      "Code": "InvalidRequestException"
    },
    "unknown_endpoint": {
      "Status": 400,
      "Code": "ResourceNotFoundException"
    },
    "unknown_rule": {
      "Status": 400,
      "Code": "ResourceNotFoundException"
    }
  },
  "unnamed": null,
  "updated": {
    "Arn": "arn:aws:route53resolver:us-east-1:000000000000:resolver-rule/rslvr-rr-5bbc5600",
    "CreationTime": "2027-01-02T07:22:23Z",
    "CreatorRequestId": "resolver-update-rule-6578485840565909469",
    "DelegationRecord": null,
    "DomainName": "update.example.com",
    "Id": "rslvr-rr-5bbc5600",
    "ModificationTime": "2027-01-02T07:22:23Z",
    "Name": "after",
    "OwnerId": "000000000000",
    "ResolverEndpointId": "rslvr-OU-45bd195f",
    "RuleType": "FORWARD",
    "ShareStatus": "NOT_SHARED",
    "Status": "COMPLETE",
    "StatusMessage": null,
    "TargetIps": [
      {
        "Ip": "10.0.0.9",
        "Ipv6": null,
        "Port": 5353,
        "Protocol": "Do53",
        "ServerNameIndication": null
      }
    ]
  }
}