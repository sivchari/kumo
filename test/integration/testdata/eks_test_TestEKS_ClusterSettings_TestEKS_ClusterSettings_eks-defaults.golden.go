{
  "AccessConfig": {
    "AuthenticationMode": "CONFIG_MAP",
    "BootstrapClusterCreatorAdminPermissions": true
  },
  "Arn": "arn:aws:eks:us-east-1:000000000000:cluster/eks-defaults",
  "CertificateAuthority": {
    "Data": "ZmFrZS1jZXJ0aWZpY2F0ZS1hdXRob3JpdHktZGF0YQ=="
  },
  "ClientRequestToken": null,
  "ComputeConfig": null,
  "ConnectorConfig": null,
  "ControlPlaneScalingConfig": null,
  "CreatedAt": "2027-01-02T17:01:06.403Z",
  "DeletionProtection": false,
  "EncryptionConfig": null,
  "Endpoint": "https://fdbb04e4.gr7.us-east-1.eks.amazonaws.com",
  "Health": {
    "Issues": null
  },
  "Id": null,
  "Identity": {
    "Oidc": {
      "Issuer": "https://oidc.eks.us-east-1.amazonaws.com/id/f4b258e8-1b02-4ded-b227-cb349050"
    }
  },
  "KubernetesNetworkConfig": {
    "ElasticLoadBalancing": null,
    "IpFamily": "ipv4",
    "ServiceIpv4Cidr": "10.100.0.0/16",
    "ServiceIpv6Cidr": null
  },
  "Logging": null,
  "Name": "eks-defaults",
  "OutpostConfig": null,
  "PlatformVersion": "eks.1",
  "RemoteNetworkConfig": null,
  "ResourcesVpcConfig": {
    "ClusterSecurityGroupId": "sg-2441e0224a78219d6",
    "EndpointPrivateAccess": false,
    "EndpointPublicAccess": true,
    "PublicAccessCidrs": [
      "0.0.0.0/0"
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