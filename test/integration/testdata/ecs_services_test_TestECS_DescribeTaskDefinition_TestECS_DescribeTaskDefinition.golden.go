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
        "Environment": null,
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
        "MountPoints": null,
        "Name": "web",
        "PortMappings": [
          {
            "AppProtocol": "",
            "ContainerPort": 80,
            "ContainerPortRange": null,
            "HostPort": null,
            "Name": null,
            "Protocol": ""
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
        "SystemControls": null,
        "Ulimits": null,
        "User": null,
        "VersionConsistency": "",
        "VolumesFrom": null,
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
        "Environment": null,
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
        "MountPoints": null,
        "Name": "web",
        "PortMappings": [
          {
            "AppProtocol": "",
            "ContainerPort": 80,
            "ContainerPortRange": null,
            "HostPort": null,
            "Name": null,
            "Protocol": ""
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
        "SystemControls": null,
        "Ulimits": null,
        "User": null,
        "VersionConsistency": "",
        "VolumesFrom": null,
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
        "Environment": null,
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
        "MountPoints": null,
        "Name": "web",
        "PortMappings": [
          {
            "AppProtocol": "",
            "ContainerPort": 80,
            "ContainerPortRange": null,
            "HostPort": null,
            "Name": null,
            "Protocol": ""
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
        "SystemControls": null,
        "Ulimits": null,
        "User": null,
        "VersionConsistency": "",
        "VolumesFrom": null,
        "WorkingDirectory": null
      }
    ],
    "revision": "first",
    "status": "ACTIVE",
    "tags": null
  },
  "4 unknown": "ClientException"
}