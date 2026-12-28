{
  "Return": true,
  "SecurityGroupRules": [
    {
      "CidrIpv4": "10.0.0.0/16",
      "CidrIpv6": null,
      "Description": null,
      "FromPort": 53,
      "GroupId": "sg-6f113866-f737-4e6",
      "GroupOwnerId": "000000000000",
      "IpProtocol": "udp",
      "IsEgress": true,
      "PrefixListId": null,
      "ReferencedGroupInfo": null,
      "SecurityGroupRuleArn": "arn:aws:ec2:us-east-1:000000000000:security-group-rule/sgr-f93a612260a214369",
      "SecurityGroupRuleId": "sgr-f93a612260a214369",
      "Tags": [],
      "ToPort": 53
    },
    {
      "CidrIpv4": "0.0.0.0/0",
      "CidrIpv6": null,
      "Description": "everything",
      "FromPort": -1,
      "GroupId": "sg-6f113866-f737-4e6",
      "GroupOwnerId": "000000000000",
      "IpProtocol": "-1",
      "IsEgress": true,
      "PrefixListId": null,
      "ReferencedGroupInfo": null,
      "SecurityGroupRuleArn": "arn:aws:ec2:us-east-1:000000000000:security-group-rule/sgr-06ef08104e779eedc",
      "SecurityGroupRuleId": "sgr-06ef08104e779eedc",
      "Tags": [],
      "ToPort": -1
    },
    {
      "CidrIpv4": null,
      "CidrIpv6": null,
      "Description": null,
      "FromPort": 443,
      "GroupId": "sg-6f113866-f737-4e6",
      "GroupOwnerId": "000000000000",
      "IpProtocol": "tcp",
      "IsEgress": true,
      "PrefixListId": "pl-63a5400a",
      "ReferencedGroupInfo": null,
      "SecurityGroupRuleArn": "arn:aws:ec2:us-east-1:000000000000:security-group-rule/sgr-ba9aa2b9084831556",
      "SecurityGroupRuleId": "sgr-ba9aa2b9084831556",
      "Tags": [],
      "ToPort": 443
    }
  ],
  "ResultMetadata": {}
}