{
  "addresses": {
    "IpAddresses": [
      {
        "Ip": "10.0.1.2",
        "Ipv6": null,
        "Status": "ATTACHED",
        "StatusMessage": null,
        "SubnetId": "subnet-2"
      },
      {
        "Ip": "10.0.0.1",
        "Ipv6": null,
        "Status": "ATTACHED",
        "StatusMessage": null,
        "SubnetId": "subnet-1"
      },
      {
        "Ip": "10.0.9.9",
        "Ipv6": null,
        "Status": "ATTACHED",
        "StatusMessage": null,
        "SubnetId": "subnet-3"
      }
    ],
    "MaxResults": null,
    "NextToken": null
  },
  "endpoint": {
    "ResolverEndpoint": {
      "Direction": "OUTBOUND",
      "Dns64Enabled": false,
      "IpAddressCount": 3,
      "Ipv6InternetAccessEnabled": false,
      "Name": null,
      "OutpostArn": null,
      "PreferredInstanceType": null,
      "Protocols": [
        "Do53"
      ],
      "ResolverEndpointType": "IPV4",
      "RniEnhancedMetricsEnabled": true,
      "SecurityGroupIds": [
        "sg-1"
      ],
      "Status": "OPERATIONAL",
      "StatusMessage": null,
      "TargetNameServerMetricsEnabled": false
    }
  },
  "rule": {
    "ResolverRule": {
      "DelegationRecord": null,
      "DomainName": "cli.example.com",
      "Name": "cli",
      "OwnerId": "000000000000",
      "RuleType": "FORWARD",
      "ShareStatus": "NOT_SHARED",
      "Status": "COMPLETE",
      "StatusMessage": null,
      "TargetIps": [
        {
          "Ip": "10.0.0.2",
          "Ipv6": null,
          "Port": 5353,
          "Protocol": "Do53",
          "ServerNameIndication": null
        }
      ]
    }
  }
}