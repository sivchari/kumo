{
  "cluster of a version no longer offered": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "unsupported Kubernetes version 1.29"
  },
  "cluster with a public service CIDR": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "serviceIpv4Cidr must be a block of /12 to /24 within 10.0.0.0/8, 172.16.0.0/12 or 192.168.0.0/16"
  },
  "cluster with a role that is no ARN": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "roleArn \"eks-cluster-role\" is not the ARN of an IAM role"
  },
  "cluster with a security group of another VPC": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "Security group sg-ID is not in VPC vpc-ID"
  },
  "cluster with a space in its name": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "Cluster name \"eks refused\" must start with a letter or digit, hold only letters, digits, hyphens and underscores, and be at most 100 characters"
  },
  "cluster with an unknown authentication mode": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "authenticationMode \"IAM\" is not one of API, API_AND_CONFIG_MAP, CONFIG_MAP"
  },
  "cluster with an unknown log type": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "Log type \"kubelet\" is not one of api, audit, authenticator, controllerManager, scheduler"
  },
  "cluster with an unknown security group": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "The security group 'sg-ID' does not exist"
  },
  "cluster with an unknown subnet": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "The subnet ID 'subnet-ID' does not exist"
  },
  "cluster with one subnet": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "Subnets specified must be in at least two different availability zones"
  },
  "cluster with subnets of one zone": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "Subnets specified must be in at least two different availability zones"
  },
  "cluster with subnets of two VPCs": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "Subnets specified must be in the same VPC"
  },
  "cluster without a name": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "Cluster name \"\" must start with a letter or digit, hold only letters, digits, hyphens and underscores, and be at most 100 characters"
  },
  "cluster without a role": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "roleArn \"\" is not the ARN of an IAM role"
  },
  "node group created again": {
    "Code": "ResourceInUseException",
    "Status": 409,
    "Message": "Nodegroup already exists with name: workers"
  },
  "node group of an unknown capacity type": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "capacityType \"FREE\" is not one of ON_DEMAND, SPOT, CAPACITY_BLOCK"
  },
  "node group of an unknown cluster": {
    "Code": "ResourceNotFoundException",
    "Status": 404,
    "Message": "No cluster found for name: eks-unknown"
  },
  "node group of another version": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "The version of a node group can only be that of its cluster, 1.36"
  },
  "node group outside the cluster VPC": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "Subnets of a node group must be in the VPC of the cluster, vpc-ID"
  },
  "node group with a launch template and a disk size": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "diskSize cannot be specified with a launch template"
  },
  "node group with a node role that is no ARN": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "nodeRole \"eks-node-role\" is not the ARN of an IAM role"
  },
  "node group with an unknown launch template": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "The specified launch template, with template name eks-unknown-template, does not exist."
  },
  "node group with an unknown security group": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "The security group 'sg-ID' does not exist"
  },
  "node group with an unknown subnet": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "The subnet ID 'subnet-ID' does not exist"
  },
  "node group with more than its maximum": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "desiredSize 5 must be between minSize 5 and maxSize 1"
  },
  "node group with part of a scaling config": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "scalingConfig takes all of minSize, maxSize and desiredSize or none of them"
  },
  "node group without a name": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "Nodegroup name \"\" must start with a letter or digit, hold only letters, digits, hyphens and underscores, and be at most 63 characters"
  },
  "node group without a node role": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "nodeRole \"\" is not the ARN of an IAM role"
  },
  "node group without subnets": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "Subnets are required"
  },
  "node groups of an unknown cluster listed": {
    "Code": "ResourceNotFoundException",
    "Status": 404,
    "Message": "No cluster found for name: eks-unknown"
  },
  "unknown node group deleted": {
    "Code": "ResourceNotFoundException",
    "Status": 404,
    "Message": "No nodegroup found for name: unknown"
  },
  "unknown node group described": {
    "Code": "ResourceNotFoundException",
    "Status": 404,
    "Message": "No nodegroup found for name: unknown"
  }
}