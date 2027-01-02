{
  "1 by family": {
    "containers": [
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
        "Memory": 128,
        "MemoryReservation": null,
        "MountPoints": [],
        "Name": "web",
        "PortMappings": [
          {
            "AppProtocol": "",
            "ContainerPort": 80,
            "ContainerPortRange": null,
            "HostPort": 0,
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
    "revision": "second",
    "status": "ACTIVE",
    "tags": null
  },
  "2 by ARN with tags": {
    "containers": [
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
        "Memory": 128,
        "MemoryReservation": null,
        "MountPoints": [],
        "Name": "web",
        "PortMappings": [
          {
            "AppProtocol": "",
            "ContainerPort": 80,
            "ContainerPortRange": null,
            "HostPort": 0,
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
    "revision": "first",
    "status": "ACTIVE",
    "tags": [
      {
        "Key": "env",
        "Value": "test"
      }
    ]
  },
  "3 by family after deregistering": {
    "containers": [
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
        "Memory": 128,
        "MemoryReservation": null,
        "MountPoints": [],
        "Name": "web",
        "PortMappings": [
          {
            "AppProtocol": "",
            "ContainerPort": 80,
            "ContainerPortRange": null,
            "HostPort": 0,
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
    "revision": "first",
    "status": "ACTIVE",
    "tags": null
  },
  "4 unknown": "ClientException"
}