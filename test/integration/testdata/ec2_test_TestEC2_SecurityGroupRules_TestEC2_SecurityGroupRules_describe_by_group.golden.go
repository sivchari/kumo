{
  "NextToken": null,
  "SecurityGroupRules": [
    {
      "CidrIpv4": "10.0.0.0/8",
      "CidrIpv6": null,
      "Description": "HTTPS from private",
      "FromPort": 443,
      "GroupId": "sg-876fca5c-8f70-4c9",
      "GroupOwnerId": "000000000000",
      "IpProtocol": "tcp",
      "IsEgress": false,
      "PrefixListId": null,
      "ReferencedGroupInfo": null,
      "SecurityGroupRuleArn": "arn:aws:ec2:us-east-1:000000000000:security-group-rule/sgr-4ba70da4bcb48bb9a",
      "SecurityGroupRuleId": "sgr-4ba70da4bcb48bb9a",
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
      "GroupId": "sg-876fca5c-8f70-4c9",
      "GroupOwnerId": "000000000000",
      "IpProtocol": "tcp",
      "IsEgress": false,
      "PrefixListId": null,
      "ReferencedGroupInfo": null,
      "SecurityGroupRuleArn": "arn:aws:ec2:us-east-1:000000000000:security-group-rule/sgr-bd13941d3db93208b",
      "SecurityGroupRuleId": "sgr-bd13941d3db93208b",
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
      "GroupId": "sg-876fca5c-8f70-4c9",
      "GroupOwnerId": "000000000000",
      "IpProtocol": "tcp",
      "IsEgress": false,
      "PrefixListId": null,
      "ReferencedGroupInfo": {
        "GroupId": "sg-3a783e6c-7e84-4cf",
        "PeeringStatus": null,
        "UserId": "000000000000",
        "VpcId": null,
        "VpcPeeringConnectionId": null
      },
      "SecurityGroupRuleArn": "arn:aws:ec2:us-east-1:000000000000:security-group-rule/sgr-65713890bff86af91",
      "SecurityGroupRuleId": "sgr-65713890bff86af91",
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
    },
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
    }
  ],
  "ResultMetadata": {}
}