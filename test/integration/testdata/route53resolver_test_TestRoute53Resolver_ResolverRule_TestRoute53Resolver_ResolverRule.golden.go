{
  "associate": {
    "Id": "rslvr-rrassoc-01fc1aa2",
    "Name": "association",
    "ResolverRuleId": "rslvr-rr-6616c4e8",
    "Status": "COMPLETE",
    "StatusMessage": null,
    "VPCId": "vpc-1"
  },
  "associations_left": 0,
  "create": {
    "Arn": "arn:aws:route53resolver:us-east-1:000000000000:resolver-rule/rslvr-rr-6616c4e8",
    "CreationTime": "2026-12-29T02:41:06Z",
    "CreatorRequestId": "resolver-rule-900890586807117756",
    "DelegationRecord": null,
    "DomainName": "example.com.",
    "Id": "rslvr-rr-6616c4e8",
    "ModificationTime": "2026-12-29T02:41:06Z",
    "Name": "first",
    "OwnerId": "000000000000",
    "ResolverEndpointId": "rslvr-OU-11752a1d",
    "RuleType": "FORWARD",
    "ShareStatus": "NOT_SHARED",
    "Status": "COMPLETE",
    "StatusMessage": null,
    "TargetIps": [
      {
        "Ip": "10.0.0.1",
        "Ipv6": null,
        "Port": 53,
        "Protocol": "Do53",
        "ServerNameIndication": null
      },
      {
        "Ip": "10.0.0.2",
        "Ipv6": null,
        "Port": 5353,
        "Protocol": "Do53",
        "ServerNameIndication": null
      }
    ]
  },
  "delete": "DELETING",
  "disassociate": "DELETING",
  "get": {
    "Arn": "arn:aws:route53resolver:us-east-1:000000000000:resolver-rule/rslvr-rr-6616c4e8",
    "CreationTime": "2026-12-29T02:41:06Z",
    "CreatorRequestId": "resolver-rule-900890586807117756",
    "DelegationRecord": null,
    "DomainName": "example.com.",
    "Id": "rslvr-rr-6616c4e8",
    "ModificationTime": "2026-12-29T02:41:06Z",
    "Name": "first",
    "OwnerId": "000000000000",
    "ResolverEndpointId": "rslvr-OU-11752a1d",
    "RuleType": "FORWARD",
    "ShareStatus": "NOT_SHARED",
    "Status": "COMPLETE",
    "StatusMessage": null,
    "TargetIps": [
      {
        "Ip": "10.0.0.1",
        "Ipv6": null,
        "Port": 53,
        "Protocol": "Do53",
        "ServerNameIndication": null
      },
      {
        "Ip": "10.0.0.2",
        "Ipv6": null,
        "Port": 5353,
        "Protocol": "Do53",
        "ServerNameIndication": null
      }
    ]
  },
  "listed": [
    {
      "Arn": "arn:aws:route53resolver:us-east-1:000000000000:resolver-rule/rslvr-rr-6616c4e8",
      "CreationTime": "2026-12-29T02:41:06Z",
      "CreatorRequestId": "resolver-rule-900890586807117756",
      "DelegationRecord": null,
      "DomainName": "example.com.",
      "Id": "rslvr-rr-6616c4e8",
      "ModificationTime": "2026-12-29T02:41:06Z",
      "Name": "first",
      "OwnerId": "000000000000",
      "ResolverEndpointId": "rslvr-OU-11752a1d",
      "RuleType": "FORWARD",
      "ShareStatus": "NOT_SHARED",
      "Status": "COMPLETE",
      "StatusMessage": null,
      "TargetIps": [
        {
          "Ip": "10.0.0.1",
          "Ipv6": null,
          "Port": 53,
          "Protocol": "Do53",
          "ServerNameIndication": null
        },
        {
          "Ip": "10.0.0.2",
          "Ipv6": null,
          "Port": 5353,
          "Protocol": "Do53",
          "ServerNameIndication": null
        }
      ]
    },
    {
      "Arn": "arn:aws:route53resolver:us-east-1:000000000000:resolver-rule/rslvr-rr-30470cc1",
      "CreationTime": "2026-12-29T02:41:06Z",
      "CreatorRequestId": "resolver-rule-8805287224647507648",
      "DelegationRecord": null,
      "DomainName": "example.com.",
      "Id": "rslvr-rr-30470cc1",
      "ModificationTime": "2026-12-29T02:41:06Z",
      "Name": "second",
      "OwnerId": "000000000000",
      "ResolverEndpointId": "rslvr-OU-11752a1d",
      "RuleType": "FORWARD",
      "ShareStatus": "NOT_SHARED",
      "Status": "COMPLETE",
      "StatusMessage": null,
      "TargetIps": [
        {
          "Ip": "10.0.0.1",
          "Ipv6": null,
          "Port": 53,
          "Protocol": "Do53",
          "ServerNameIndication": null
        },
        {
          "Ip": "10.0.0.2",
          "Ipv6": null,
          "Port": 5353,
          "Protocol": "Do53",
          "ServerNameIndication": null
        }
      ]
    }
  ],
  "listed_associations": [
    {
      "Id": "rslvr-rrassoc-01fc1aa2",
      "Name": "association",
      "ResolverRuleId": "rslvr-rr-6616c4e8",
      "Status": "COMPLETE",
      "StatusMessage": null,
      "VPCId": "vpc-1"
    }
  ],
  "refusal_duplicate": {
    "Status": 400,
    "Code": "ResourceExistsException"
  },
  "refusal_get_deleted": {
    "Status": 400,
    "Code": "ResourceNotFoundException"
  },
  "refusal_in_use": {
    "Status": 400,
    "Code": "ResourceInUseException"
  },
  "refusal_no_request_id": {
    "Status": 400,
    "Code": "InvalidParameterException"
  },
  "refusal_no_vpc": {
    "Status": 400,
    "Code": "InvalidParameterException"
  },
  "refusal_other_vpc": {
    "Status": 400,
    "Code": "ResourceNotFoundException"
  },
  "refusal_unknown_rule": {
    "Status": 400,
    "Code": "ResourceNotFoundException"
  }
}