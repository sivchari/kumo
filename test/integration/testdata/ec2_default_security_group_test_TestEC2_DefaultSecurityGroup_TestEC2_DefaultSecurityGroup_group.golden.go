{
  "Description": "default VPC security group",
  "GroupId": "sg-e1741f3f-d03b-497",
  "GroupName": "default",
  "IpPermissions": [
    {
      "FromPort": null,
      "IpProtocol": "-1",
      "IpRanges": [],
      "Ipv6Ranges": [],
      "PrefixListIds": [],
      "ToPort": null,
      "UserIdGroupPairs": [
        {
          "Description": null,
          "GroupId": "sg-e1741f3f-d03b-497",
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
  "VpcId": "vpc-295cdc5d-b840-4f5"
}