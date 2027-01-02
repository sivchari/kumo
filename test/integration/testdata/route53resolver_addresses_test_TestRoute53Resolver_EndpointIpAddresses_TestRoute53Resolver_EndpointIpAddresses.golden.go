{
  "added": [
    {
      "CreationTime": "2027-01-02T07:29:48Z",
      "Ip": "10.0.1.2",
      "IpId": "rslvr-ip-79ea05ad",
      "Ipv6": null,
      "ModificationTime": "2027-01-02T07:29:48Z",
      "Status": "ATTACHED",
      "StatusMessage": null,
      "SubnetId": "subnet-b"
    },
    {
      "CreationTime": "2027-01-02T07:29:48Z",
      "Ip": "10.0.9.9",
      "IpId": "rslvr-ip-cc9b4738",
      "Ipv6": null,
      "ModificationTime": "2027-01-02T07:29:48Z",
      "Status": "ATTACHED",
      "StatusMessage": null,
      "SubnetId": "subnet-c"
    },
    {
      "CreationTime": "2027-01-02T07:29:48Z",
      "Ip": "10.0.0.1",
      "IpId": "rslvr-ip-e2651c07",
      "Ipv6": null,
      "ModificationTime": "2027-01-02T07:29:48Z",
      "Status": "ATTACHED",
      "StatusMessage": null,
      "SubnetId": "subnet-a"
    },
    {
      "CreationTime": "2027-01-02T07:29:48Z",
      "Ip": "10.0.2.3",
      "IpId": "rslvr-ip-f50e0c7f",
      "Ipv6": null,
      "ModificationTime": "2027-01-02T07:29:48Z",
      "Status": "ATTACHED",
      "StatusMessage": null,
      "SubnetId": "subnet-c"
    }
  ],
  "counts": [
    3,
    4,
    3,
    2
  ],
  "dualstack": [
    {
      "CreationTime": "2027-01-02T07:29:51Z",
      "Ip": "10.0.2.3",
      "IpId": "rslvr-ip-71835a0d",
      "Ipv6": "2001:db8::3",
      "ModificationTime": "2027-01-02T07:29:51Z",
      "Status": "ATTACHED",
      "StatusMessage": null,
      "SubnetId": "subnet-c"
    },
    {
      "CreationTime": "2027-01-02T07:29:51Z",
      "Ip": "10.0.1.2",
      "IpId": "rslvr-ip-c8e075f6",
      "Ipv6": "2001:db8::2",
      "ModificationTime": "2027-01-02T07:29:51Z",
      "Status": "ATTACHED",
      "StatusMessage": null,
      "SubnetId": "subnet-1"
    },
    {
      "CreationTime": "2027-01-02T07:29:51Z",
      "Ip": "10.0.0.1",
      "IpId": "rslvr-ip-fa87d20f",
      "Ipv6": "2001:db8::1",
      "ModificationTime": "2027-01-02T07:29:51Z",
      "Status": "ATTACHED",
      "StatusMessage": null,
      "SubnetId": "subnet-1"
    }
  ],
  "ipv6": [
    {
      "CreationTime": "2027-01-02T07:29:48Z",
      "Ip": null,
      "IpId": "rslvr-ip-00000001",
      "Ipv6": "2001:db8::1",
      "ModificationTime": "2027-01-02T07:29:48Z",
      "Status": "ATTACHED",
      "StatusMessage": null,
      "SubnetId": "subnet-1"
    },
    {
      "CreationTime": "2027-01-02T07:29:48Z",
      "Ip": null,
      "IpId": "rslvr-ip-00000002",
      "Ipv6": "2001:db8::2",
      "ModificationTime": "2027-01-02T07:29:48Z",
      "Status": "ATTACHED",
      "StatusMessage": null,
      "SubnetId": "subnet-1"
    }
  ],
  "left": [
    {
      "CreationTime": "2027-01-02T07:29:48Z",
      "Ip": "10.0.1.2",
      "IpId": "rslvr-ip-79ea05ad",
      "Ipv6": null,
      "ModificationTime": "2027-01-02T07:29:48Z",
      "Status": "ATTACHED",
      "StatusMessage": null,
      "SubnetId": "subnet-b"
    },
    {
      "CreationTime": "2027-01-02T07:29:48Z",
      "Ip": "10.0.0.1",
      "IpId": "rslvr-ip-e2651c07",
      "Ipv6": null,
      "ModificationTime": "2027-01-02T07:29:48Z",
      "Status": "ATTACHED",
      "StatusMessage": null,
      "SubnetId": "subnet-a"
    }
  ],
  "refusals": {
    "below_two": {
      "Status": 400,
      "Code": "InvalidRequestException"
    },
    "nothing_to_add": {
      "Status": 400,
      "Code": "InvalidParameterException"
    },
    "nothing_to_remove": {
      "Status": 400,
      "Code": "InvalidParameterException"
    },
    "other_subnet": {
      "Status": 400,
      "Code": "ResourceNotFoundException"
    },
    "taken": {
      "Status": 400,
      "Code": "ResourceExistsException"
    },
    "too_many": {
      "Status": 400,
      "Code": "LimitExceededException"
    },
    "two_in_subnet": {
      "Status": 400,
      "Code": "InvalidRequestException"
    },
    "unknown_endpoint": {
      "Status": 400,
      "Code": "ResourceNotFoundException"
    }
  }
}