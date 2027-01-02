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
  "ComputeConfig": {
    "Enabled": true,
    "NodePools": [
      "general-purpose",
      "system"
    ],
    "NodeRoleArn": "arn:aws:iam::123456789012:role/eks-node-role"
  },
  "ConnectorConfig": null,
  "ControlPlaneScalingConfig": {
    "Tier": "tier-xl"
  },
  "CreatedAt": "2027-01-02T17:01:06.396Z",
  "DeletionProtection": false,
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
  "Endpoint": "https://31db748d.gr7.us-east-1.eks.amazonaws.com",
  "Health": {
    "Issues": null
  },
  "Id": null,
  "Identity": {
    "Oidc": {
      "Issuer": "https://oidc.eks.us-east-1.amazonaws.com/id/9e3b119c-d6fe-4277-8f53-64bdbee7"
    }
  },
  "KubernetesNetworkConfig": {
    "ElasticLoadBalancing": {
      "Enabled": true
    },
    "IpFamily": "ipv4",
    "ServiceIpv4Cidr": "172.20.0.0/16",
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
  "RemoteNetworkConfig": {
    "RemoteNodeNetworks": [
      {
        "Cidrs": [
          "192.168.10.0/24"
        ]
      }
    ],
    "RemotePodNetworks": [
      {
        "Cidrs": [
          "192.168.20.0/24"
        ]
      }
    ]
  },
  "ResourcesVpcConfig": {
    "ClusterSecurityGroupId": "sg-f266780341ce8c9f1",
    "EndpointPrivateAccess": true,
    "EndpointPublicAccess": true,
    "PublicAccessCidrs": [
      "203.0.113.0/24"
    ],
    "SecurityGroupIds": [
      "sg-03c8b21c3bd73dc8b",
      "sg-4265aa2705a682908"
    ],
    "SubnetIds": [
      "subnet-9bf3d6a8fb4de0cea",
      "subnet-61ad20367ec28d0b2"
    ],
    "VpcId": "vpc-37b6b2ad05dd6aa2b"
  },
  "RoleArn": "arn:aws:iam::123456789012:role/eks-cluster-role",
  "Status": "ACTIVE",
  "StorageConfig": {
    "BlockStorage": {
      "Enabled": true
    }
  },
  "Tags": {
    "env": "test",
    "team": "platform"
  },
  "UpgradePolicy": {
    "SupportType": "STANDARD"
  },
  "Version": "1.33",
  "ZonalShiftConfig": {
    "Enabled": true
  }
}