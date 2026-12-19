{
  "Return": true,
  "SecurityGroupRules": [
    {
      "CidrIpv4": "10.0.0.0/16",
      "CidrIpv6": null,
      "Description": null,
      "FromPort": 53,
      "GroupId": "sg-876fca5c-8f70-4c9",
      "GroupOwnerId": "000000000000",
      "IpProtocol": "udp",
      "IsEgress": true,
      "PrefixListId": null,
      "ReferencedGroupInfo": null,
      "SecurityGroupRuleArn": "arn:aws:ec2:us-east-1:000000000000:security-group-rule/sgr-5ba811cc1cc63e321",
      "SecurityGroupRuleId": "sgr-5ba811cc1cc63e321",
      "Tags": [],
      "ToPort": 53
    },
    {
      "CidrIpv4": "0.0.0.0/0",
      "CidrIpv6": null,
      "Description": "everything",
      "FromPort": -1,
      "GroupId": "sg-876fca5c-8f70-4c9",
      "GroupOwnerId": "000000000000",
      "IpProtocol": "-1",
      "IsEgress": true,
      "PrefixListId": null,
      "ReferencedGroupInfo": null,
      "SecurityGroupRuleArn": "arn:aws:ec2:us-east-1:000000000000:security-group-rule/sgr-46999417ffde79553",
      "SecurityGroupRuleId": "sgr-46999417ffde79553",
      "Tags": [],
      "ToPort": -1
    }
  ],
  "ResultMetadata": {}
}