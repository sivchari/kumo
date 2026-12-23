{
  "LaunchTemplateVersions": [
    {
      "CreateTime": "2026-12-23T07:54:31.333Z",
      "CreatedBy": "arn:aws:iam::000000000000:root",
      "DefaultVersion": true,
      "LaunchTemplateData": {
        "BlockDeviceMappings": null,
        "CapacityReservationSpecification": null,
        "CpuOptions": null,
        "CreditSpecification": null,
        "DisableApiStop": null,
        "DisableApiTermination": null,
        "EbsOptimized": null,
        "ElasticGpuSpecifications": null,
        "ElasticInferenceAccelerators": null,
        "EnclaveOptions": null,
        "HibernationOptions": null,
        "IamInstanceProfile": null,
        "ImageId": "ami-requirements",
        "InstanceInitiatedShutdownBehavior": "",
        "InstanceMarketOptions": null,
        "InstanceRequirements": {
          "AcceleratorCount": null,
          "AcceleratorManufacturers": null,
          "AcceleratorNames": null,
          "AcceleratorTotalMemoryMiB": null,
          "AcceleratorTypes": null,
          "AllowedInstanceTypes": [
            "m5.*"
          ],
          "BareMetal": "",
          "BaselineEbsBandwidthMbps": null,
          "BaselinePerformanceFactors": {
            "Cpu": {
              "References": [
                {
                  "InstanceFamily": "c5"
                }
              ]
            }
          },
          "BurstablePerformance": "",
          "CpuManufacturers": [
            "intel",
            "amd"
          ],
          "ExcludedInstanceTypes": null,
          "InstanceGenerations": null,
          "LocalStorage": "",
          "LocalStorageTypes": null,
          "MaxSpotPriceAsPercentageOfOptimalOnDemandPrice": null,
          "MemoryGiBPerVCpu": {
            "Max": null,
            "Min": 1.5
          },
          "MemoryMiB": {
            "Max": null,
            "Min": 4096
          },
          "NetworkBandwidthGbps": null,
          "NetworkInterfaceCount": null,
          "OnDemandMaxPricePercentageOverLowestPrice": null,
          "RequireEncryptionInTransit": null,
          "RequireHibernateSupport": null,
          "SpotMaxPricePercentageOverLowestPrice": null,
          "TotalLocalStorageGB": null,
          "VCpuCount": {
            "Max": 4,
            "Min": 2
          }
        },
        "InstanceType": "",
        "KernelId": null,
        "KeyName": null,
        "LicenseSpecifications": null,
        "MaintenanceOptions": null,
        "MetadataOptions": null,
        "Monitoring": null,
        "NetworkInterfaces": null,
        "NetworkPerformanceOptions": null,
        "Operator": null,
        "Placement": null,
        "PrivateDnsNameOptions": null,
        "RamDiskId": null,
        "SecurityGroupIds": null,
        "SecurityGroups": null,
        "TagSpecifications": null,
        "UserData": null
      },
      "LaunchTemplateId": "lt-16a0dea252e882a6e",
      "LaunchTemplateName": "it-lt-requirements",
      "Operator": null,
      "VersionDescription": null,
      "VersionNumber": 1
    }
  ],
  "NextToken": null,
  "ResultMetadata": {}
}