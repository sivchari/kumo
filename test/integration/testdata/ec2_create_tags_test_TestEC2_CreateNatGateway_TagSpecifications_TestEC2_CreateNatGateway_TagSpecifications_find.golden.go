{
  "NatGateways": [
    {
      "AttachedAppliances": null,
      "AutoProvisionZones": "",
      "AutoScalingIps": "",
      "AvailabilityMode": "",
      "ConnectivityType": "private",
      "CreateTime": null,
      "DeleteTime": null,
      "FailureCode": null,
      "FailureMessage": null,
      "NatGatewayAddresses": [
        {
          "AllocationId": null,
          "AssociationId": null,
          "AvailabilityZone": null,
          "AvailabilityZoneId": null,
          "FailureMessage": null,
          "IsPrimary": true,
          "NetworkInterfaceId": "eni-eea1b566525b77609",
          "PrivateIp": "10.102.1.4",
          "PublicIp": null,
          "Status": "succeeded"
        }
      ],
      "NatGatewayId": "nat-c59d776f-0020-464",
      "ProvisionedBandwidth": null,
      "RouteTableId": null,
      "State": "available",
      "SubnetId": "subnet-11e8c2de-b205-450",
      "Tags": [
        {
          "Key": "Name",
          "Value": "tagged-nat"
        },
        {
          "Key": "env",
          "Value": "dev"
        }
      ],
      "VpcId": "vpc-8da4c798-0997-46f"
    }
  ],
  "NextToken": null,
  "ResultMetadata": {}
}