{
  "NetworkAcls": [
    {
      "Associations": [],
      "Entries": [
        {
          "CidrBlock": "0.0.0.0/0",
          "Egress": true,
          "IcmpTypeCode": null,
          "Ipv6CidrBlock": null,
          "PortRange": null,
          "Protocol": "-1",
          "RuleAction": "deny",
          "RuleNumber": 32767
        },
        {
          "CidrBlock": "10.1.0.0/16",
          "Egress": false,
          "IcmpTypeCode": null,
          "Ipv6CidrBlock": null,
          "PortRange": {
            "From": 443,
            "To": 443
          },
          "Protocol": "6",
          "RuleAction": "deny",
          "RuleNumber": 100
        },
        {
          "CidrBlock": "0.0.0.0/0",
          "Egress": false,
          "IcmpTypeCode": null,
          "Ipv6CidrBlock": null,
          "PortRange": null,
          "Protocol": "-1",
          "RuleAction": "deny",
          "RuleNumber": 32767
        }
      ],
      "IsDefault": false,
      "NetworkAclId": "acl-cd43f3575ab6f88ca",
      "OwnerId": "000000000000",
      "Tags": [],
      "VpcId": "vpc-bf3ff0d6-27ae-447"
    }
  ],
  "NextToken": null,
  "ResultMetadata": {}
}