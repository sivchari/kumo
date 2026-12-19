{
  "Return": true,
  "RevokedSecurityGroupRules": [
    {
      "CidrIpv4": "10.0.0.0/8",
      "CidrIpv6": null,
      "Description": null,
      "FromPort": 22,
      "GroupId": "sg-ed5f9ff2-8e38-4e5",
      "IpProtocol": "tcp",
      "IsEgress": false,
      "PrefixListId": null,
      "ReferencedGroupId": null,
      "SecurityGroupRuleId": "sgr-b20c3092cc6b6ad7f",
      "ToPort": 22
    }
  ],
  "UnknownIpPermissions": [
    {
      "FromPort": 80,
      "IpProtocol": "tcp",
      "IpRanges": [
        {
          "CidrIp": "192.168.0.0/16",
          "Description": null
        }
      ],
      "Ipv6Ranges": [],
      "PrefixListIds": [],
      "ToPort": 80,
      "UserIdGroupPairs": []
    }
  ],
  "ResultMetadata": {}
}