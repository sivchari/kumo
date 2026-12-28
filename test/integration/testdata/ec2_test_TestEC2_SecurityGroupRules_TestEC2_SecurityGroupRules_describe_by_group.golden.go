{
  "NextToken": null,
  "SecurityGroupRules": [
    {
      "CidrIpv4": "10.0.0.0/8",
      "CidrIpv6": null,
      "Description": "HTTPS from private",
      "FromPort": 443,
      "GroupId": "sg-6f113866-f737-4e6",
      "GroupOwnerId": "000000000000",
      "IpProtocol": "tcp",
      "IsEgress": false,
      "PrefixListId": null,
      "ReferencedGroupInfo": null,
      "SecurityGroupRuleArn": "arn:aws:ec2:us-east-1:000000000000:security-group-rule/sgr-24a664167b670e2cd",
      "SecurityGroupRuleId": "sgr-24a664167b670e2cd",
      "Tags": [
        {
          "Key": "Name",
          "Value": "kumo-test-sgr"
        }
      ],
      "ToPort": 443
    },
    {
      "CidrIpv4": null,
      "CidrIpv6": "2001:db8::/32",
      "Description": "HTTPS over IPv6",
      "FromPort": 443,
      "GroupId": "sg-6f113866-f737-4e6",
      "GroupOwnerId": "000000000000",
      "IpProtocol": "tcp",
      "IsEgress": false,
      "PrefixListId": null,
      "ReferencedGroupInfo": null,
      "SecurityGroupRuleArn": "arn:aws:ec2:us-east-1:000000000000:security-group-rule/sgr-44759a5f5bd19ae3d",
      "SecurityGroupRuleId": "sgr-44759a5f5bd19ae3d",
      "Tags": [
        {
          "Key": "Name",
          "Value": "kumo-test-sgr"
        }
      ],
      "ToPort": 443
    },
    {
      "CidrIpv4": null,
      "CidrIpv6": null,
      "Description": "PostgreSQL from db",
      "FromPort": 5432,
      "GroupId": "sg-6f113866-f737-4e6",
      "GroupOwnerId": "000000000000",
      "IpProtocol": "tcp",
      "IsEgress": false,
      "PrefixListId": null,
      "ReferencedGroupInfo": {
        "GroupId": "sg-53ffcb88-b567-41f",
        "PeeringStatus": null,
        "UserId": "000000000000",
        "VpcId": null,
        "VpcPeeringConnectionId": null
      },
      "SecurityGroupRuleArn": "arn:aws:ec2:us-east-1:000000000000:security-group-rule/sgr-42d9c036540702727",
      "SecurityGroupRuleId": "sgr-42d9c036540702727",
      "Tags": [
        {
          "Key": "Name",
          "Value": "kumo-test-sgr"
        }
      ],
      "ToPort": 5432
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
    },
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
    }
  ],
  "ResultMetadata": {}
}