[
  {
    "Name": "spotTemplate",
    "Code": "ValidationError",
    "Message": "Incompatible launch template: You cannot use a launch template that is set to request Spot Instances (InstanceMarketOptions) when you configure an Auto Scaling group with a mixed instances policy. Add a different launch template to the group and try again."
  },
  {
    "Name": "noLaunchTemplate",
    "Code": "ValidationError",
    "Message": "A MixedInstancesPolicy requires a LaunchTemplate with a LaunchTemplateSpecification"
  },
  {
    "Name": "weightedCapacity",
    "Code": "ValidationError",
    "Message": "Only a WeightedCapacity of 1 in every override is supported by kumo"
  },
  {
    "Name": "instanceRequirements",
    "Code": "ValidationError",
    "Message": "InstanceRequirements is not supported by kumo, use InstanceType"
  },
  {
    "Name": "lowestPriceOnDemand",
    "Code": "ValidationError",
    "Message": "OnDemandAllocationStrategy lowest-price is not supported: kumo has no prices. Use prioritized."
  },
  {
    "Name": "unknownSpotStrategy",
    "Code": "ValidationError",
    "Message": "Invalid SpotAllocationStrategy: cheapest"
  },
  {
    "Name": "percentageAbove100",
    "Code": "ValidationError",
    "Message": "OnDemandPercentageAboveBaseCapacity must be 0 to 100"
  },
  {
    "Name": "poolsWithoutLowestPrice",
    "Code": "ValidationError",
    "Message": "SpotInstancePools is only valid with the lowest-price SpotAllocationStrategy"
  },
  {
    "Name": "warmPool",
    "Code": "ValidationError",
    "Message": "Warm pools don't support Spot Instances within mixed instance groups. The mixed instances policy must be configured for On-Demand Instances only."
  },
  {
    "Name": "weightedWarmPool",
    "Code": "ValidationError",
    "Message": "Warm pools aren't supported with weighted mixed instance groups."
  }
]