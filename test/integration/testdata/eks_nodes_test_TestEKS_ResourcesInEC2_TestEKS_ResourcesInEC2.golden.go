{
  "nodes": [
    {
      "InstanceType": "m5.large",
      "ImageID": "ami-0a1b2c3d4e5f60001",
      "Lifecycle": "spot",
      "State": "running"
    },
    {
      "InstanceType": "m5.large",
      "ImageID": "ami-0a1b2c3d4e5f60001",
      "Lifecycle": "spot",
      "State": "running"
    }
  ],
  "sizes": [
    1,
    3,
    2
  ],
  "tags": {
    "eks:cluster-name": "eks-resources",
    "eks:nodegroup-name": "workers",
    "k8s.io/cluster-autoscaler/eks-resources": "owned",
    "k8s.io/cluster-autoscaler/enabled": "true",
    "kubernetes.io/cluster/eks-resources": "owned"
  }
}