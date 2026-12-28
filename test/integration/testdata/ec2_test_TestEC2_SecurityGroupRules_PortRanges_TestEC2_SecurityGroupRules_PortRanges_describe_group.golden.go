{
  "NextToken": null,
  "SecurityGroups": [
    {
      "Description": "kumo-test-sgr-port-ranges",
      "GroupId": "sg-a3f67f7d-0ed0-4e4",
      "GroupName": "kumo-test-sgr-port-ranges",
      "IpPermissions": [
        {
          "FromPort": -1,
          "IpProtocol": "icmp",
          "IpRanges": [
            {
              "CidrIp": "10.8.0.0/16",
              "Description": null
            }
          ],
          "Ipv6Ranges": [],
          "PrefixListIds": [],
          "ToPort": -1,
          "UserIdGroupPairs": []
        },
        {
          "FromPort": 8,
          "IpProtocol": "icmp",
          "IpRanges": [
            {
              "CidrIp": "10.8.0.0/16",
              "Description": null
            }
          ],
          "Ipv6Ranges": [],
          "PrefixListIds": [],
          "ToPort": 0,
          "UserIdGroupPairs": []
        },
        {
          "FromPort": -1,
          "IpProtocol": "icmpv6",
          "IpRanges": [],
          "Ipv6Ranges": [
            {
              "CidrIpv6": "2001:db8::/32",
              "Description": null
            }
          ],
          "PrefixListIds": [],
          "ToPort": -1,
          "UserIdGroupPairs": []
        },
        {
          "FromPort": -1,
          "IpProtocol": "tcp",
          "IpRanges": [
            {
              "CidrIp": "10.8.0.0/16",
              "Description": null
            }
          ],
          "Ipv6Ranges": [],
          "PrefixListIds": [],
          "ToPort": -1,
          "UserIdGroupPairs": []
        },
        {
          "FromPort": 0,
          "IpProtocol": "udp",
          "IpRanges": [
            {
              "CidrIp": "10.8.0.0/16",
              "Description": null
            }
          ],
          "Ipv6Ranges": [],
          "PrefixListIds": [],
          "ToPort": 65535,
          "UserIdGroupPairs": []
        },
        {
          "FromPort": -1,
          "IpProtocol": "47",
          "IpRanges": [
            {
              "CidrIp": "10.8.0.0/16",
              "Description": null
            }
          ],
          "Ipv6Ranges": [],
          "PrefixListIds": [],
          "ToPort": -1,
          "UserIdGroupPairs": []
        },
        {
          "FromPort": 25,
          "IpProtocol": "tcp",
          "IpRanges": [
            {
              "CidrIp": "10.8.0.0/16",
              "Description": null
            }
          ],
          "Ipv6Ranges": [],
          "PrefixListIds": [],
          "ToPort": 25,
          "UserIdGroupPairs": []
        },
        {
          "FromPort": 22,
          "IpProtocol": "tcp",
          "IpRanges": [
            {
              "CidrIp": "10.9.0.0/16",
              "Description": null
            }
          ],
          "Ipv6Ranges": [],
          "PrefixListIds": [],
          "ToPort": 22,
          "UserIdGroupPairs": []
        }
      ],
      "IpPermissionsEgress": [
        {
          "FromPort": null,
          "IpProtocol": "-1",
          "IpRanges": [
            {
              "CidrIp": "0.0.0.0/0",
              "Description": null
            }
          ],
          "Ipv6Ranges": [],
          "PrefixListIds": [],
          "ToPort": null,
          "UserIdGroupPairs": []
        }
      ],
      "OwnerId": "000000000000",
      "SecurityGroupArn": null,
      "Tags": [],
      "VpcId": null
    }
  ],
  "ResultMetadata": {}
}