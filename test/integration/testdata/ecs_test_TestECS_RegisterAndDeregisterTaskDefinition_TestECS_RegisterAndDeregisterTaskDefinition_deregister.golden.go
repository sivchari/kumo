{
  "TaskDefinition": {
    "Compatibilities": [
      "EC2",
      "FARGATE"
    ],
    "ContainerDefinitions": [
      {
        "Command": null,
        "Cpu": 0,
        "CredentialSpecs": null,
        "DependsOn": null,
        "DisableNetworking": null,
        "DnsSearchDomains": null,
        "DnsServers": null,
        "DockerLabels": null,
        "DockerSecurityOptions": null,
        "EntryPoint": null,
        "Environment": [],
        "EnvironmentFiles": null,
        "Essential": true,
        "ExtraHosts": null,
        "FirelensConfiguration": null,
        "HealthCheck": null,
        "Hostname": null,
        "Image": "nginx:latest",
        "Interactive": null,
        "Links": null,
        "LinuxParameters": null,
        "LogConfiguration": null,
        "Memory": 512,
        "MemoryReservation": null,
        "MountPoints": [],
        "Name": "test-container",
        "PortMappings": [
          {
            "AppProtocol": "",
            "ContainerPort": 80,
            "ContainerPortRange": null,
            "HostPort": 8080,
            "Name": null,
            "Protocol": "tcp"
          }
        ],
        "Privileged": null,
        "PseudoTerminal": null,
        "ReadonlyRootFilesystem": null,
        "RepositoryCredentials": null,
        "ResourceRequirements": null,
        "RestartPolicy": null,
        "Secrets": null,
        "StartTimeout": null,
        "StopTimeout": null,
        "SystemControls": [],
        "Ulimits": null,
        "User": null,
        "VersionConsistency": "",
        "VolumesFrom": [],
        "WorkingDirectory": null
      }
    ],
    "Cpu": "256",
    "DeregisteredAt": "2027-01-02T15:19:18.483Z",
    "EnableFaultInjection": false,
    "EphemeralStorage": null,
    "ExecutionRoleArn": null,
    "Family": "test-task-definition",
    "InferenceAccelerators": null,
    "IpcMode": "",
    "Memory": "512",
    "NetworkMode": "awsvpc",
    "PidMode": "",
    "PlacementConstraints": [],
    "ProxyConfiguration": null,
    "RegisteredAt": "2027-01-02T15:19:18.482Z",
    "RegisteredBy": "arn:aws:iam::000000000000:root",
    "RequiresAttributes": null,
    "RequiresCompatibilities": [
      "FARGATE"
    ],
    "Revision": 1,
    "RuntimePlatform": null,
    "Status": "INACTIVE",
    "TaskDefinitionArn": "arn:aws:ecs:us-east-1:000000000000:task-definition/test-task-definition:1",
    "TaskRoleArn": null,
    "Volumes": []
  },
  "ResultMetadata": {}
}