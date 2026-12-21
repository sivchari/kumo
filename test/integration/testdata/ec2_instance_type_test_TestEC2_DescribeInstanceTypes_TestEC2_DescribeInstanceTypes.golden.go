{
  "InstanceTypes": [
    {
      "AutoRecoverySupported": true,
      "BareMetal": false,
      "BurstablePerformanceSupported": false,
      "CurrentGeneration": true,
      "DedicatedHostsSupported": true,
      "EbsInfo": {
        "AttachmentLimitType": "",
        "EbsCards": null,
        "EbsOptimizedInfo": {
          "BaselineBandwidthInMbps": 1250,
          "BaselineIops": 6000,
          "BaselineThroughputInMBps": 156.25,
          "MaximumBandwidthInMbps": 10000,
          "MaximumIops": 40000,
          "MaximumThroughputInMBps": 1250
        },
        "EbsOptimizedSupport": "default",
        "EncryptionSupport": "supported",
        "MaximumEbsAttachments": null,
        "MaximumEbsCards": null,
        "NvmeSupport": "required"
      },
      "FpgaInfo": null,
      "FreeTierEligible": false,
      "GpuInfo": null,
      "HibernationSupported": true,
      "Hypervisor": "nitro",
      "InferenceAcceleratorInfo": null,
      "InstanceStorageInfo": null,
      "InstanceStorageSupported": false,
      "InstanceType": "c6i.xlarge",
      "MediaAcceleratorInfo": null,
      "MemoryInfo": {
        "SizeInMiB": 8192
      },
      "NetworkInfo": {
        "BandwidthWeightings": null,
        "DefaultNetworkCardIndex": 0,
        "EfaInfo": null,
        "EfaSupported": false,
        "EnaSrdSupported": null,
        "EnaSupport": "required",
        "EncryptionInTransitSupported": true,
        "FlexibleEnaQueuesSupport": "",
        "Ipv4AddressesPerInterface": 15,
        "Ipv6AddressesPerInterface": 15,
        "Ipv6Supported": true,
        "MaximumNetworkCards": 1,
        "MaximumNetworkInterfaces": 4,
        "NetworkCards": [
          {
            "AdditionalFlexibleNetworkInterfaces": null,
            "BaselineBandwidthInGbps": null,
            "DefaultEnaQueueCountPerInterface": null,
            "MaximumEnaQueueCount": null,
            "MaximumEnaQueueCountPerInterface": null,
            "MaximumNetworkInterfaces": 4,
            "NetworkCardIndex": 0,
            "NetworkPerformance": "Up to 12.5 Gigabit",
            "PeakBandwidthInGbps": null
          }
        ],
        "NetworkPerformance": "Up to 12.5 Gigabit"
      },
      "NeuronInfo": null,
      "NitroEnclavesSupport": "supported",
      "NitroTpmInfo": {
        "SupportedVersions": [
          "2.0"
        ]
      },
      "NitroTpmSupport": "supported",
      "PhcSupport": "",
      "PlacementGroupInfo": {
        "SupportedStrategies": [
          "cluster",
          "partition",
          "spread"
        ]
      },
      "ProcessorInfo": {
        "Manufacturer": "Intel",
        "SupportedArchitectures": [
          "x86_64"
        ],
        "SupportedFeatures": null,
        "SustainedClockSpeedInGhz": 3.5
      },
      "RebootMigrationSupport": "",
      "SupportedBootModes": [
        "legacy-bios",
        "uefi"
      ],
      "SupportedRootDeviceTypes": [
        "ebs"
      ],
      "SupportedUsageClasses": [
        "on-demand",
        "spot"
      ],
      "SupportedVirtualizationTypes": [
        "hvm"
      ],
      "VCpuInfo": {
        "DefaultCores": 2,
        "DefaultThreadsPerCore": 2,
        "DefaultVCpus": 4,
        "ValidCores": [
          1,
          2
        ],
        "ValidThreadsPerCore": [
          1,
          2
        ]
      }
    },
    {
      "AutoRecoverySupported": true,
      "BareMetal": false,
      "BurstablePerformanceSupported": true,
      "CurrentGeneration": true,
      "DedicatedHostsSupported": false,
      "EbsInfo": {
        "AttachmentLimitType": "",
        "EbsCards": null,
        "EbsOptimizedInfo": null,
        "EbsOptimizedSupport": "unsupported",
        "EncryptionSupport": "supported",
        "MaximumEbsAttachments": null,
        "MaximumEbsCards": null,
        "NvmeSupport": "unsupported"
      },
      "FpgaInfo": null,
      "FreeTierEligible": true,
      "GpuInfo": null,
      "HibernationSupported": true,
      "Hypervisor": "xen",
      "InferenceAcceleratorInfo": null,
      "InstanceStorageInfo": null,
      "InstanceStorageSupported": false,
      "InstanceType": "t2.micro",
      "MediaAcceleratorInfo": null,
      "MemoryInfo": {
        "SizeInMiB": 1024
      },
      "NetworkInfo": {
        "BandwidthWeightings": null,
        "DefaultNetworkCardIndex": 0,
        "EfaInfo": null,
        "EfaSupported": false,
        "EnaSrdSupported": null,
        "EnaSupport": "unsupported",
        "EncryptionInTransitSupported": false,
        "FlexibleEnaQueuesSupport": "",
        "Ipv4AddressesPerInterface": 2,
        "Ipv6AddressesPerInterface": 2,
        "Ipv6Supported": true,
        "MaximumNetworkCards": 1,
        "MaximumNetworkInterfaces": 2,
        "NetworkCards": [
          {
            "AdditionalFlexibleNetworkInterfaces": null,
            "BaselineBandwidthInGbps": null,
            "DefaultEnaQueueCountPerInterface": null,
            "MaximumEnaQueueCount": null,
            "MaximumEnaQueueCountPerInterface": null,
            "MaximumNetworkInterfaces": 2,
            "NetworkCardIndex": 0,
            "NetworkPerformance": "Low to Moderate",
            "PeakBandwidthInGbps": null
          }
        ],
        "NetworkPerformance": "Low to Moderate"
      },
      "NeuronInfo": null,
      "NitroEnclavesSupport": "unsupported",
      "NitroTpmInfo": null,
      "NitroTpmSupport": "unsupported",
      "PhcSupport": "",
      "PlacementGroupInfo": {
        "SupportedStrategies": [
          "partition",
          "spread"
        ]
      },
      "ProcessorInfo": {
        "Manufacturer": "Intel",
        "SupportedArchitectures": [
          "i386",
          "x86_64"
        ],
        "SupportedFeatures": null,
        "SustainedClockSpeedInGhz": 3.3
      },
      "RebootMigrationSupport": "",
      "SupportedBootModes": [
        "legacy-bios"
      ],
      "SupportedRootDeviceTypes": [
        "ebs"
      ],
      "SupportedUsageClasses": [
        "on-demand",
        "spot"
      ],
      "SupportedVirtualizationTypes": [
        "hvm"
      ],
      "VCpuInfo": {
        "DefaultCores": 1,
        "DefaultThreadsPerCore": 1,
        "DefaultVCpus": 1,
        "ValidCores": [
          1
        ],
        "ValidThreadsPerCore": [
          1
        ]
      }
    },
    {
      "AutoRecoverySupported": true,
      "BareMetal": false,
      "BurstablePerformanceSupported": true,
      "CurrentGeneration": true,
      "DedicatedHostsSupported": false,
      "EbsInfo": {
        "AttachmentLimitType": "",
        "EbsCards": null,
        "EbsOptimizedInfo": {
          "BaselineBandwidthInMbps": 87,
          "BaselineIops": 500,
          "BaselineThroughputInMBps": 10.875,
          "MaximumBandwidthInMbps": 2085,
          "MaximumIops": 11800,
          "MaximumThroughputInMBps": 260.625
        },
        "EbsOptimizedSupport": "default",
        "EncryptionSupport": "supported",
        "MaximumEbsAttachments": null,
        "MaximumEbsCards": null,
        "NvmeSupport": "required"
      },
      "FpgaInfo": null,
      "FreeTierEligible": true,
      "GpuInfo": null,
      "HibernationSupported": true,
      "Hypervisor": "nitro",
      "InferenceAcceleratorInfo": null,
      "InstanceStorageInfo": null,
      "InstanceStorageSupported": false,
      "InstanceType": "t3.micro",
      "MediaAcceleratorInfo": null,
      "MemoryInfo": {
        "SizeInMiB": 1024
      },
      "NetworkInfo": {
        "BandwidthWeightings": null,
        "DefaultNetworkCardIndex": 0,
        "EfaInfo": null,
        "EfaSupported": false,
        "EnaSrdSupported": null,
        "EnaSupport": "required",
        "EncryptionInTransitSupported": false,
        "FlexibleEnaQueuesSupport": "",
        "Ipv4AddressesPerInterface": 2,
        "Ipv6AddressesPerInterface": 2,
        "Ipv6Supported": true,
        "MaximumNetworkCards": 1,
        "MaximumNetworkInterfaces": 2,
        "NetworkCards": [
          {
            "AdditionalFlexibleNetworkInterfaces": null,
            "BaselineBandwidthInGbps": null,
            "DefaultEnaQueueCountPerInterface": null,
            "MaximumEnaQueueCount": null,
            "MaximumEnaQueueCountPerInterface": null,
            "MaximumNetworkInterfaces": 2,
            "NetworkCardIndex": 0,
            "NetworkPerformance": "Up to 5 Gigabit",
            "PeakBandwidthInGbps": null
          }
        ],
        "NetworkPerformance": "Up to 5 Gigabit"
      },
      "NeuronInfo": null,
      "NitroEnclavesSupport": "unsupported",
      "NitroTpmInfo": {
        "SupportedVersions": [
          "2.0"
        ]
      },
      "NitroTpmSupport": "supported",
      "PhcSupport": "",
      "PlacementGroupInfo": {
        "SupportedStrategies": [
          "partition",
          "spread"
        ]
      },
      "ProcessorInfo": {
        "Manufacturer": "Intel",
        "SupportedArchitectures": [
          "x86_64"
        ],
        "SupportedFeatures": null,
        "SustainedClockSpeedInGhz": 3.1
      },
      "RebootMigrationSupport": "",
      "SupportedBootModes": [
        "legacy-bios",
        "uefi"
      ],
      "SupportedRootDeviceTypes": [
        "ebs"
      ],
      "SupportedUsageClasses": [
        "on-demand",
        "spot"
      ],
      "SupportedVirtualizationTypes": [
        "hvm"
      ],
      "VCpuInfo": {
        "DefaultCores": 1,
        "DefaultThreadsPerCore": 2,
        "DefaultVCpus": 2,
        "ValidCores": [
          1
        ],
        "ValidThreadsPerCore": [
          1,
          2
        ]
      }
    },
    {
      "AutoRecoverySupported": true,
      "BareMetal": false,
      "BurstablePerformanceSupported": true,
      "CurrentGeneration": true,
      "DedicatedHostsSupported": false,
      "EbsInfo": {
        "AttachmentLimitType": "",
        "EbsCards": null,
        "EbsOptimizedInfo": {
          "BaselineBandwidthInMbps": 174,
          "BaselineIops": 1000,
          "BaselineThroughputInMBps": 21.75,
          "MaximumBandwidthInMbps": 2085,
          "MaximumIops": 11800,
          "MaximumThroughputInMBps": 260.625
        },
        "EbsOptimizedSupport": "default",
        "EncryptionSupport": "supported",
        "MaximumEbsAttachments": null,
        "MaximumEbsCards": null,
        "NvmeSupport": "required"
      },
      "FpgaInfo": null,
      "FreeTierEligible": false,
      "GpuInfo": null,
      "HibernationSupported": true,
      "Hypervisor": "nitro",
      "InferenceAcceleratorInfo": null,
      "InstanceStorageInfo": null,
      "InstanceStorageSupported": false,
      "InstanceType": "t4g.small",
      "MediaAcceleratorInfo": null,
      "MemoryInfo": {
        "SizeInMiB": 2048
      },
      "NetworkInfo": {
        "BandwidthWeightings": null,
        "DefaultNetworkCardIndex": 0,
        "EfaInfo": null,
        "EfaSupported": false,
        "EnaSrdSupported": null,
        "EnaSupport": "required",
        "EncryptionInTransitSupported": false,
        "FlexibleEnaQueuesSupport": "",
        "Ipv4AddressesPerInterface": 4,
        "Ipv6AddressesPerInterface": 4,
        "Ipv6Supported": true,
        "MaximumNetworkCards": 1,
        "MaximumNetworkInterfaces": 3,
        "NetworkCards": [
          {
            "AdditionalFlexibleNetworkInterfaces": null,
            "BaselineBandwidthInGbps": null,
            "DefaultEnaQueueCountPerInterface": null,
            "MaximumEnaQueueCount": null,
            "MaximumEnaQueueCountPerInterface": null,
            "MaximumNetworkInterfaces": 3,
            "NetworkCardIndex": 0,
            "NetworkPerformance": "Up to 5 Gigabit",
            "PeakBandwidthInGbps": null
          }
        ],
        "NetworkPerformance": "Up to 5 Gigabit"
      },
      "NeuronInfo": null,
      "NitroEnclavesSupport": "unsupported",
      "NitroTpmInfo": {
        "SupportedVersions": [
          "2.0"
        ]
      },
      "NitroTpmSupport": "supported",
      "PhcSupport": "",
      "PlacementGroupInfo": {
        "SupportedStrategies": [
          "partition",
          "spread"
        ]
      },
      "ProcessorInfo": {
        "Manufacturer": "AWS",
        "SupportedArchitectures": [
          "arm64"
        ],
        "SupportedFeatures": null,
        "SustainedClockSpeedInGhz": 2.5
      },
      "RebootMigrationSupport": "",
      "SupportedBootModes": [
        "uefi"
      ],
      "SupportedRootDeviceTypes": [
        "ebs"
      ],
      "SupportedUsageClasses": [
        "on-demand",
        "spot"
      ],
      "SupportedVirtualizationTypes": [
        "hvm"
      ],
      "VCpuInfo": {
        "DefaultCores": 2,
        "DefaultThreadsPerCore": 1,
        "DefaultVCpus": 2,
        "ValidCores": [],
        "ValidThreadsPerCore": []
      }
    }
  ],
  "NextToken": null,
  "ResultMetadata": {}
}