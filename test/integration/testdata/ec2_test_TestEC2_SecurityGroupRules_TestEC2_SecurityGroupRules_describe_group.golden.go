{
  "NextToken": null,
  "SecurityGroups": [
    {
      "Description": "kumo-test-sgr-web",
      "GroupId": "sg-6f113866-f737-4e6",
      "GroupName": "kumo-test-sgr-web",
      "IpPermissions": [
        {
          "FromPort": 443,
          "IpProtocol": "tcp",
          "IpRanges": [
            {
              "CidrIp": "10.0.0.0/8",
              "Description": "HTTPS from private"
            }
          ],
          "Ipv6Ranges": [
            {
              "CidrIpv6": "2001:db8::/32",
              "Description": "HTTPS over IPv6"
            }
          ],
          "PrefixListIds": [],
          "ToPort": 443,
          "UserIdGroupPairs": []
        },
        {
          "FromPort": 5432,
          "IpProtocol": "tcp",
          "IpRanges": [],
          "Ipv6Ranges": [],
          "PrefixListIds": [],
          "ToPort": 5432,
          "UserIdGroupPairs": [
            {
              "Description": "PostgreSQL from db",
              "GroupId": "sg-53ffcb88-b567-41f",
              "GroupName": null,
              "PeeringStatus": null,
              "UserId": "000000000000",
              "VpcId": null,
              "VpcPeeringConnectionId": null
            }
          ]
        }
      ],
      "IpPermissionsEgress": [
        {
          "FromPort": 53,
          "IpProtocol": "udp",
          "IpRanges": [
            {
              "CidrIp": "10.0.0.0/16",
              "Description": null
            }
          ],
          "Ipv6Ranges": [],
          "PrefixListIds": [],
          "ToPort": 53,
          "UserIdGroupPairs": []
        },
        {
          "FromPort": null,
          "IpProtocol": "-1",
          "IpRanges": [
            {
              "CidrIp": "0.0.0.0/0",
              "Description": "everything"
            }
          ],
          "Ipv6Ranges": [],
          "PrefixListIds": [],
          "ToPort": null,
          "UserIdGroupPairs": []
        },
        {
          "FromPort": 443,
          "IpProtocol": "tcp",
          "IpRanges": [],
          "Ipv6Ranges": [],
          "PrefixListIds": [
            {
              "Description": null,
              "PrefixListId": "pl-63a5400a"
            }
          ],
          "ToPort": 443,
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