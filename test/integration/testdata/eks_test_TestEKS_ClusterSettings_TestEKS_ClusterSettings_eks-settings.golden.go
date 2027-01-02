{
  "AccessConfig": {
    "AuthenticationMode": "API",
    "BootstrapClusterCreatorAdminPermissions": false
  },
  "Arn": "arn:aws:eks:us-east-1:000000000000:cluster/eks-settings",
  "CertificateAuthority": {
    "Data": "ZmFrZS1jZXJ0aWZpY2F0ZS1hdXRob3JpdHktZGF0YQ=="
  },
  "ClientRequestToken": null,
  "ComputeConfig": null,
  "ConnectorConfig": null,
  "ControlPlaneScalingConfig": null,
  "CreatedAt": "2027-01-02T16:14:05.948Z",
  "DeletionProtection": null,
  "EncryptionConfig": [
    {
      "Provider": {
        "KeyArn": "arn:aws:kms:us-east-1:123456789012:key/eks"
      },
      "Resources": [
        "secrets"
      ]
    }
  ],
  "Endpoint": "https://37497bba.gr7.us-east-1.eks.amazonaws.com",
  "Health": {
    "Issues": null
  },
  "Id": null,
  "Identity": {
    "Oidc": {
      "Issuer": "https://oidc.eks.us-east-1.amazonaws.com/id/86208708-9f45-4b2b-ad3b-c4590c55"
    }
  },
  "KubernetesNetworkConfig": {
    "ElasticLoadBalancing": null,
    "IpFamily": "ipv4",
    "ServiceIpv4Cidr": "10.100.0.0/16",
    "ServiceIpv6Cidr": null
  },
  "Logging": {
    "ClusterLogging": [
      {
        "Enabled": true,
        "Types": [
          "api",
          "audit"
        ]
      }
    ]
  },
  "Name": "eks-settings",
  "OutpostConfig": null,
  "PlatformVersion": "eks.1",
  "RemoteNetworkConfig": null,
  "ResourcesVpcConfig": {
    "ClusterSecurityGroupId": "sg-f81b7cdf-1883-48f",
    "EndpointPrivateAccess": true,
    "EndpointPublicAccess": true,
    "PublicAccessCidrs": [
      "203.0.113.0/24"
    ],
    "SecurityGroupIds": [
      "sg-22222222",
      "sg-11111111"
    ],
    "SubnetIds": [
      "subnet-22222222",
      "subnet-11111111"
    ],
    "VpcId": "vpc-bdbaa7b2-3f0a-44a"
  },
  "RoleArn": "arn:aws:iam::123456789012:role/eks-cluster-role",
  "Status": "ACTIVE",
  "StorageConfig": null,
  "Tags": {
    "env": "test",
    "team": "platform"
  },
  "UpgradePolicy": null,
  "Version": "1.33",
  "ZonalShiftConfig": null
}