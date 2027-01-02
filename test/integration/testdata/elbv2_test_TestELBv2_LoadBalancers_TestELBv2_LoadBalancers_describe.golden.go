{
  "elb-internal": [
    {
      "AvailabilityZones": [
        {
          "LoadBalancerAddresses": null,
          "OutpostId": null,
          "SourceNatIpv6Prefixes": null,
          "SubnetId": "subnet-one",
          "ZoneName": "us-east-1a"
        },
        {
          "LoadBalancerAddresses": null,
          "OutpostId": null,
          "SourceNatIpv6Prefixes": null,
          "SubnetId": "subnet-two",
          "ZoneName": "us-east-1b"
        }
      ],
      "CanonicalHostedZoneId": "Z35SXDOTRQ7X7K",
      "CustomerOwnedIpv4Pool": null,
      "DNSName": "elb-internal dns",
      "EnablePrefixForIpv6SourceNat": "",
      "EnforceSecurityGroupInboundRulesOnPrivateLinkTraffic": "on",
      "IpAddressType": "dualstack",
      "IpamPools": null,
      "LoadBalancerArn": "elb-internal arn",
      "LoadBalancerName": "elb-internal",
      "Scheme": "internal",
      "SecurityGroups": [
        "sg-one",
        "sg-two"
      ],
      "State": {
        "Code": "active",
        "Reason": null
      },
      "Type": "network",
      "VpcId": "elb-internal vpc"
    }
  ],
  "elb-public": [
    {
      "AvailabilityZones": [
        {
          "LoadBalancerAddresses": null,
          "OutpostId": null,
          "SourceNatIpv6Prefixes": null,
          "SubnetId": "subnet-one",
          "ZoneName": "us-east-1a"
        },
        {
          "LoadBalancerAddresses": null,
          "OutpostId": null,
          "SourceNatIpv6Prefixes": null,
          "SubnetId": "subnet-two",
          "ZoneName": "us-east-1b"
        },
        {
          "LoadBalancerAddresses": null,
          "OutpostId": null,
          "SourceNatIpv6Prefixes": null,
          "SubnetId": "subnet-three",
          "ZoneName": "us-east-1c"
        }
      ],
      "CanonicalHostedZoneId": "Z35SXDOTRQ7X7K",
      "CustomerOwnedIpv4Pool": null,
      "DNSName": "elb-public dns",
      "EnablePrefixForIpv6SourceNat": "",
      "EnforceSecurityGroupInboundRulesOnPrivateLinkTraffic": null,
      "IpAddressType": "ipv4",
      "IpamPools": null,
      "LoadBalancerArn": "elb-public arn",
      "LoadBalancerName": "elb-public",
      "Scheme": "internet-facing",
      "SecurityGroups": [],
      "State": {
        "Code": "active",
        "Reason": null
      },
      "Type": "application",
      "VpcId": "elb-public vpc"
    }
  ]
}