{
  "1 ports": [
    {
      "AppProtocol": "",
      "ContainerPort": 80,
      "ContainerPortRange": null,
      "HostPort": 80,
      "Name": null,
      "Protocol": "tcp"
    }
  ],
  "2 settings": [
    {
      "Name": "containerInsights",
      "Value": "enabled"
    }
  ],
  "2 tags": [
    {
      "Key": "env",
      "Value": "test"
    }
  ],
  "3 created": {
    "desired": 1,
    "managed": true,
    "running": 1,
    "subnets": [
      "subnet-cli"
    ]
  },
  "4 scaled to zero": {
    "desired": 0,
    "managed": false,
    "running": 0,
    "subnets": [
      "subnet-cli"
    ]
  }
}