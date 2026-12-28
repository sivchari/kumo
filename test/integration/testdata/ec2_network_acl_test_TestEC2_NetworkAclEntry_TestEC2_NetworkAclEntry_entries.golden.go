[
  {
    "CidrBlock": "0.0.0.0/0",
    "Egress": true,
    "IcmpTypeCode": {
      "Code": -1,
      "Type": 8
    },
    "Ipv6CidrBlock": null,
    "PortRange": null,
    "Protocol": "1",
    "RuleAction": "allow",
    "RuleNumber": 100
  },
  {
    "CidrBlock": null,
    "Egress": true,
    "IcmpTypeCode": null,
    "Ipv6CidrBlock": "::/0",
    "PortRange": null,
    "Protocol": "-1",
    "RuleAction": "allow",
    "RuleNumber": 101
  },
  {
    "CidrBlock": "0.0.0.0/0",
    "Egress": true,
    "IcmpTypeCode": null,
    "Ipv6CidrBlock": null,
    "PortRange": {
      "From": 443,
      "To": 443
    },
    "Protocol": "6",
    "RuleAction": "allow",
    "RuleNumber": 120
  },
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
    "CidrBlock": "10.0.0.0/24",
    "Egress": false,
    "IcmpTypeCode": null,
    "Ipv6CidrBlock": null,
    "PortRange": {
      "From": 53,
      "To": 54
    },
    "Protocol": "17",
    "RuleAction": "allow",
    "RuleNumber": 110
  },
  {
    "CidrBlock": "10.1.0.0/16",
    "Egress": false,
    "IcmpTypeCode": null,
    "Ipv6CidrBlock": null,
    "PortRange": {
      "From": 80,
      "To": 80
    },
    "Protocol": "6",
    "RuleAction": "allow",
    "RuleNumber": 120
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
]