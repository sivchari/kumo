{
  "Compatibilities": [
    "EC2",
    "FARGATE"
  ],
  "ContainerDefinitions": [
    {
      "Command": null,
      "Cpu": 512,
      "CredentialSpecs": null,
      "DependsOn": [
        {
          "Condition": "SUCCESS",
          "ContainerName": "init"
        }
      ],
      "DisableNetworking": null,
      "DnsSearchDomains": null,
      "DnsServers": null,
      "DockerLabels": {
        "team": "a"
      },
      "DockerSecurityOptions": null,
      "EntryPoint": null,
      "Environment": [
        {
          "Name": "STAGE",
          "Value": "test"
        }
      ],
      "EnvironmentFiles": [
        {
          "Type": "s3",
          "Value": "arn:aws:s3:::env/app.env"
        }
      ],
      "Essential": true,
      "ExtraHosts": null,
      "FirelensConfiguration": null,
      "HealthCheck": {
        "Command": [
          "CMD",
          "true"
        ],
        "Interval": 30,
        "Retries": 3,
        "StartPeriod": null,
        "Timeout": 5
      },
      "Hostname": null,
      "Image": "nginx:latest",
      "Interactive": null,
      "Links": null,
      "LinuxParameters": {
        "Capabilities": {
          "Add": null,
          "Drop": [
            "ALL"
          ]
        },
        "Devices": null,
        "InitProcessEnabled": true,
        "MaxSwap": null,
        "SharedMemorySize": null,
        "Swappiness": null,
        "Tmpfs": null
      },
      "LogConfiguration": {
        "LogDriver": "awslogs",
        "Options": {
          "awslogs-group": "app"
        },
        "SecretOptions": null
      },
      "Memory": 1024,
      "MemoryReservation": 512,
      "MountPoints": [
        {
          "ContainerPath": "/scratch",
          "ReadOnly": null,
          "SourceVolume": "scratch"
        }
      ],
      "Name": "app",
      "PortMappings": [
        {
          "AppProtocol": "",
          "ContainerPort": 80,
          "ContainerPortRange": null,
          "HostPort": 80,
          "Name": "web",
          "Protocol": "tcp"
        }
      ],
      "Privileged": null,
      "PseudoTerminal": null,
      "ReadonlyRootFilesystem": null,
      "RepositoryCredentials": {
        "CredentialsParameter": "arn:aws:secretsmanager:us-east-1:000000000000:secret:registry"
      },
      "ResourceRequirements": null,
      "RestartPolicy": null,
      "Secrets": [
        {
          "Name": "TOKEN",
          "ValueFrom": "arn:aws:ssm:us-east-1:000000000000:parameter/token"
        }
      ],
      "StartTimeout": null,
      "StopTimeout": 20,
      "SystemControls": [],
      "Ulimits": [
        {
          "HardLimit": 2048,
          "Name": "nofile",
          "SoftLimit": 1024
        }
      ],
      "User": "1000",
      "VersionConsistency": "",
      "VolumesFrom": [],
      "WorkingDirectory": "/srv"
    },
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
      "Essential": false,
      "ExtraHosts": null,
      "FirelensConfiguration": null,
      "HealthCheck": null,
      "Hostname": null,
      "Image": "busybox",
      "Interactive": null,
      "Links": null,
      "LinuxParameters": null,
      "LogConfiguration": null,
      "Memory": null,
      "MemoryReservation": null,
      "MountPoints": [],
      "Name": "init",
      "PortMappings": [],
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
  "Cpu": "1024",
  "DeregisteredAt": null,
  "EnableFaultInjection": false,
  "EphemeralStorage": {
    "SizeInGiB": 40
  },
  "ExecutionRoleArn": null,
  "Family": null,
  "InferenceAccelerators": null,
  "IpcMode": "task",
  "Memory": "2048",
  "NetworkMode": "awsvpc",
  "PidMode": "task",
  "PlacementConstraints": [
    {
      "Expression": "attribute:ecs.os-type == linux",
      "Type": "memberOf"
    }
  ],
  "ProxyConfiguration": {
    "ContainerName": "app",
    "Properties": [
      {
        "Name": "AppPorts",
        "Value": "80"
      }
    ],
    "Type": "APPMESH"
  },
  "RegisteredAt": null,
  "RegisteredBy": "arn:aws:iam::000000000000:root",
  "RequiresAttributes": null,
  "RequiresCompatibilities": null,
  "Revision": 0,
  "RuntimePlatform": {
    "CpuArchitecture": "ARM64",
    "OperatingSystemFamily": "LINUX"
  },
  "Status": "ACTIVE",
  "TaskDefinitionArn": null,
  "TaskRoleArn": "arn:aws:iam::000000000000:role/task",
  "Volumes": [
    {
      "ConfiguredAtLaunch": null,
      "DockerVolumeConfiguration": null,
      "EfsVolumeConfiguration": null,
      "FsxWindowsFileServerVolumeConfiguration": null,
      "Host": {
        "SourcePath": null
      },
      "Name": "scratch"
    },
    {
      "ConfiguredAtLaunch": null,
      "DockerVolumeConfiguration": null,
      "EfsVolumeConfiguration": null,
      "FsxWindowsFileServerVolumeConfiguration": null,
      "Host": {
        "SourcePath": "/var/data"
      },
      "Name": "host"
    },
    {
      "ConfiguredAtLaunch": null,
      "DockerVolumeConfiguration": {
        "Autoprovision": null,
        "Driver": "local",
        "DriverOpts": null,
        "Labels": null,
        "Scope": "task"
      },
      "EfsVolumeConfiguration": null,
      "FsxWindowsFileServerVolumeConfiguration": null,
      "Host": null,
      "Name": "docker"
    },
    {
      "ConfiguredAtLaunch": null,
      "DockerVolumeConfiguration": null,
      "EfsVolumeConfiguration": {
        "FileSystemId": "fs-12345678",
        "AuthorizationConfig": null,
        "RootDirectory": null,
        "TransitEncryption": "ENABLED",
        "TransitEncryptionPort": null
      },
      "FsxWindowsFileServerVolumeConfiguration": null,
      "Host": null,
      "Name": "shared"
    }
  ]
}