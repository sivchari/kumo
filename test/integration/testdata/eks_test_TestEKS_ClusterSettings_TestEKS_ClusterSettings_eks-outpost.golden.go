{
  "AccessConfig": {
    "AuthenticationMode": "CONFIG_MAP",
    "BootstrapClusterCreatorAdminPermissions": true
  },
  "Arn": "arn:aws:eks:us-east-1:000000000000:cluster/eks-outpost",
  "CertificateAuthority": {
    "Data": "ZmFrZS1jZXJ0aWZpY2F0ZS1hdXRob3JpdHktZGF0YQ=="
  },
  "ClientRequestToken": null,
  "ComputeConfig": null,
  "ConnectorConfig": null,
  "ControlPlaneScalingConfig": null,
  "CreatedAt": "2027-01-02T17:01:06.483Z",
  "DeletionProtection": false,
  "EncryptionConfig": null,
  "Endpoint": "https://bf34297d.gr7.us-east-1.eks.amazonaws.com",
  "Health": {
    "Issues": null
  },
  "Id": null,
  "Identity": {
    "Oidc": {
      "Issuer": "https://oidc.eks.us-east-1.amazonaws.com/id/d5e23d7c-1415-492a-af15-6bc91b37"
    }
  },
  "KubernetesNetworkConfig": {
    "ElasticLoadBalancing": null,
    "IpFamily": "ipv4",
    "ServiceIpv4Cidr": "10.100.0.0/16",
    "ServiceIpv6Cidr": null
  },
  "Logging": null,
  "Name": "eks-outpost",
  "OutpostConfig": {
    "ControlPlaneInstanceType": "m5.large",
    "OutpostArns": [
      "arn:aws:outposts:us-east-1:123456789012:outpost/op-0123456789abcdef0"
    ],
    "ControlPlanePlacement": {
      "GroupName": "control-plane"
    }
  },
  "PlatformVersion": "eks.1",
  "RemoteNetworkConfig": null,
  "ResourcesVpcConfig": {
    "ClusterSecurityGroupId": "sg-8a4e5284209b708ed",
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