{
  "AMI type with a template that names an AMI": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "amiType, releaseVersion and version cannot be specified with a launch template that names an AMI"
  },
  "imaged": {
    "amiType": "CUSTOM",
    "diskSize": null,
    "instanceTypes": null,
    "nodes": [
      {
        "InstanceType": "t3.medium",
        "ImageID": "ami-0123456789abcdef0",
        "Lifecycle": "",
        "State": "running"
      }
    ],
    "releaseVersion": "ami-0123456789abcdef0",
    "templateVersion": "1"
  },
  "instance types with a template that names one": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "instanceTypes cannot be specified with a launch template that names an instance type"
  },
  "typed": {
    "amiType": "AL2023_x86_64_STANDARD",
    "diskSize": null,
    "instanceTypes": null,
    "nodes": [
      {
        "InstanceType": "m6i.large",
        "ImageID": "ami-0a1b2c3d4e5f60001",
        "Lifecycle": "",
        "State": "running"
      }
    ],
    "releaseVersion": "1.36-20231116",
    "templateVersion": "1"
  }
}