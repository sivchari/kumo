[
  {
    "Name": "duplicate",
    "Code": "AlreadyExists",
    "Message": "AutoScalingGroup by this name already exists - A group with the name asg-it-group already exists"
  },
  {
    "Name": "configurationInUse",
    "Code": "ResourceInUse",
    "Message": "Cannot delete launch configuration asg-it-group because it is attached to AutoScalingGroup asg-it-group"
  },
  {
    "Name": "desiredAboveMax",
    "Code": "ValidationError",
    "Message": "Desired capacity:5 must be between the specified min size:1 and max size:4"
  },
  {
    "Name": "deleteNotEmpty",
    "Code": "ResourceInUse",
    "Message": "You cannot delete an AutoScalingGroup while there are instances or pending Spot instance request(s) still in the group."
  },
  {
    "Name": "minAboveMax",
    "Code": "ValidationError",
    "Message": "Max bound, 4, must be greater than or equal to min bound, 9"
  },
  {
    "Name": "launchTemplate",
    "Code": "ValidationError",
    "Message": "Launch templates and mixed instances policies are not supported: kumo's EC2 has no launch templates. Use LaunchConfigurationName."
  },
  {
    "Name": "unknownGroup",
    "Code": "ValidationError",
    "Message": "AutoScalingGroup name not found - AutoScalingGroup: asg-it-group-missing not found"
  },
  {
    "Name": "noZone",
    "Code": "ValidationError",
    "Message": "At least one Availability Zone or VPC Subnet is required."
  },
  {
    "Name": "unknownConfiguration",
    "Code": "ValidationError",
    "Message": "Launch configuration name not found - Launch configuration asg-it-group-missing not found"
  }
]