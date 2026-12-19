{
  "NextToken": null,
  "SecurityGroups": [
    {
      "Description": "kumo-test-sgr-web",
      "GroupId": "sg-876fca5c-8f70-4c9",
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
              "GroupId": "sg-3a783e6c-7e84-4cf",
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