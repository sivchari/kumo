{
  "LoadBalancers": [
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
      "CreatedTime": "2027-01-02T13:49:18.85Z",
      "CustomerOwnedIpv4Pool": null,
      "DNSName": "cli-elbv2-8e081d5c.us-east-1.elb.amazonaws.com",
      "EnablePrefixForIpv6SourceNat": "",
      "EnforceSecurityGroupInboundRulesOnPrivateLinkTraffic": null,
      "IpAddressType": "ipv4",
      "IpamPools": null,
      "LoadBalancerArn": "arn:aws:elasticloadbalancing:us-east-1:000000000000:loadbalancer/app/cli-elbv2/8e081d5c-fb5f-43f",
      "LoadBalancerName": "cli-elbv2",
      "Scheme": "internet-facing",
      "SecurityGroups": [],
      "State": {
        "Code": "active",
        "Reason": null
      },
      "Type": "application",
      "VpcId": "vpc-e351b22e"
    }
  ],
  "ResultMetadata": {}
}