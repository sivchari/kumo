{
  "AccessConfig": {
    "AuthenticationMode": "CONFIG_MAP",
    "BootstrapClusterCreatorAdminPermissions": true
  },
  "Arn": "arn:aws:eks:us-east-1:000000000000:cluster/eks-ipv6",
  "CertificateAuthority": {
    "Data": "ZmFrZS1jZXJ0aWZpY2F0ZS1hdXRob3JpdHktZGF0YQ=="
  },
  "ClientRequestToken": null,
  "ComputeConfig": null,
  "ConnectorConfig": null,
  "ControlPlaneScalingConfig": null,
  "CreatedAt": "2027-01-02T17:01:06.458Z",
  "DeletionProtection": false,
  "EncryptionConfig": null,
  "Endpoint": "https://af223dc8.gr7.us-east-1.eks.amazonaws.com",
  "Health": {
    "Issues": null
  },
  "Id": null,
  "Identity": {
    "Oidc": {
      "Issuer": "https://oidc.eks.us-east-1.amazonaws.com/id/8abf774e-6b36-4e38-8dfc-bbb5cae9"
    }
  },
  "KubernetesNetworkConfig": {
    "ElasticLoadBalancing": null,
    "IpFamily": "ipv6",
    "ServiceIpv4Cidr": null,
    "ServiceIpv6Cidr": "fd2d:e6be:2ddd::/108"
  },
  "Logging": null,
  "Name": "eks-ipv6",
  "OutpostConfig": null,
  "PlatformVersion": "eks.1",
  "RemoteNetworkConfig": null,
  "ResourcesVpcConfig": {
    "ClusterSecurityGroupId": "sg-9411425f0f840c5dd",
    "EndpointPrivateAccess": false,
    "EndpointPublicAccess": true,
    "PublicAccessCidrs": [
      "0.0.0.0/0",
      "::/0"
    ],
    "SecurityGroupIds": null,
    "SubnetIds": [
      "subnet-61ad20367ec28d0b2",
      "subnet-9bf3d6a8fb4de0cea"
    ],
    "VpcId": "vpc-37b6b2ad05dd6aa2b"
  },
  "RoleArn": "arn:aws:iam::123456789012:role/eks-cluster-role",
  "Status": "ACTIVE",
  "StorageConfig": null,
  "Tags": null,
  "UpgradePolicy": {
    "SupportType": "EXTENDED"
  },
  "Version": "1.36",
  "ZonalShiftConfig": null
}