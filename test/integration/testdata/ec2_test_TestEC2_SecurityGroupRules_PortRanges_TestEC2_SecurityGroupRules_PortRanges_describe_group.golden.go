{
  "NextToken": null,
  "SecurityGroups": [
    {
      "Description": "kumo-test-sgr-port-ranges",
      "GroupId": "sg-78d86cf9-6bb8-429",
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
      "IpPermissionsEgress": [],
      "OwnerId": "000000000000",
      "SecurityGroupArn": null,
      "Tags": [],
      "VpcId": null
    }
  ],
  "ResultMetadata": {}
}