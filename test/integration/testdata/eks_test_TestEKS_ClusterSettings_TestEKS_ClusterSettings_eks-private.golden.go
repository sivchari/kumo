{
  "AccessConfig": null,
  "Arn": "arn:aws:eks:us-east-1:000000000000:cluster/eks-private",
  "CertificateAuthority": {
    "Data": "ZmFrZS1jZXJ0aWZpY2F0ZS1hdXRob3JpdHktZGF0YQ=="
  },
  "ClientRequestToken": null,
  "ComputeConfig": null,
  "ConnectorConfig": null,
  "ControlPlaneScalingConfig": null,
  "CreatedAt": "2027-01-02T16:14:05.953Z",
  "DeletionProtection": null,
  "EncryptionConfig": null,
  "Endpoint": "https://a2c142f6.gr7.us-east-1.eks.amazonaws.com",
  "Health": {
    "Issues": null
  },
  "Id": null,
  "Identity": {
    "Oidc": {
      "Issuer": "https://oidc.eks.us-east-1.amazonaws.com/id/eefcc931-d266-421a-acbc-f86a78ae"
    }
  },
  "KubernetesNetworkConfig": {
    "ElasticLoadBalancing": null,
    "IpFamily": "ipv4",
    "ServiceIpv4Cidr": "10.100.0.0/16",
    "ServiceIpv6Cidr": null
  },
  "Logging": null,
  "Name": "eks-private",
  "OutpostConfig": null,
  "PlatformVersion": "eks.1",
  "RemoteNetworkConfig": null,
  "ResourcesVpcConfig": {
    "ClusterSecurityGroupId": "sg-c93a2d2e-1b1f-4e9",
    "EndpointPrivateAccess": true,
    "EndpointPublicAccess": false,
    "PublicAccessCidrs": [
      "0.0.0.0/0"
    ],
    "SecurityGroupIds": null,
    "SubnetIds": [
      "subnet-11111111",
      "subnet-22222222"
    ],
    "VpcId": "vpc-26119ad2-8745-4d7"
  },
  "RoleArn": "arn:aws:iam::123456789012:role/eks-cluster-role",
  "Status": "ACTIVE",
  "StorageConfig": null,
  "Tags": null,
  "UpgradePolicy": null,
  "Version": "1.29",
  "ZonalShiftConfig": null
}