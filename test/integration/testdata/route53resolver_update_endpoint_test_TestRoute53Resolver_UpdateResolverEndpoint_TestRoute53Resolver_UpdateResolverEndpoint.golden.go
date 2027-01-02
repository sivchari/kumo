{
  "created": {
    "Arn": "arn:aws:route53resolver:us-east-1:000000000000:resolver-endpoint/rslvr-IN-1c821be3",
    "CreationTime": "2027-01-02T07:26:09Z",
    "CreatorRequestId": "resolver-update-endpoint-5299089797100127709",
    "Direction": "INBOUND",
    "Dns64Enabled": true,
    "HostVPCId": "vpc-6486af06",
    "Id": "rslvr-IN-1c821be3",
    "IpAddressCount": 2,
    "Ipv6InternetAccessEnabled": false,
    "ModificationTime": "2027-01-02T07:26:09Z",
    "Name": "before",
    "OutpostArn": null,
    "PreferredInstanceType": null,
    "Protocols": [
      "Do53"
    ],
    "ResolverEndpointType": "IPV4",
    "RniEnhancedMetricsEnabled": true,
    "SecurityGroupIds": [
      "sg-1"
    ],
    "Status": "OPERATIONAL",
    "StatusMessage": null,
    "TargetNameServerMetricsEnabled": false
  },
  "dualstack": [
    {
      "CreationTime": "2027-01-02T07:26:09Z",
      "Ip": "10.0.1.2",
      "IpId": "rslvr-ip-b803d1a0",
      "Ipv6": "2001:db8::1",
      "ModificationTime": "2027-01-02T07:26:09Z",
      "Status": "ATTACHED",
      "StatusMessage": null,
      "SubnetId": "subnet-1"
    },
    {
      "CreationTime": "2027-01-02T07:26:09Z",
      "Ip": "10.0.0.1",
      "IpId": "rslvr-ip-dda45d08",
      "Ipv6": "2001:db8::99",
      "ModificationTime": "2027-01-02T07:26:09Z",
      "Status": "ATTACHED",
      "StatusMessage": null,
      "SubnetId": "subnet-1"
    }
  ],
  "kept": {
    "Arn": "arn:aws:route53resolver:us-east-1:000000000000:resolver-endpoint/rslvr-OU-4d7cd228",
    "CreationTime": "2027-01-02T07:26:09Z",
    "CreatorRequestId": "resolver-update-endpoint-188429800961122363",
    "Direction": "OUTBOUND",
    "Dns64Enabled": false,
    "HostVPCId": "vpc-99152835",
    "Id": "rslvr-OU-4d7cd228",
    "IpAddressCount": 2,
    "Ipv6InternetAccessEnabled": true,
    "ModificationTime": "2027-01-02T07:26:09Z",
    "Name": "renamed",
    "OutpostArn": null,
    "PreferredInstanceType": null,
    "Protocols": [
      "Do53",
      "DoH"
    ],
    "ResolverEndpointType": "DUALSTACK",
    "RniEnhancedMetricsEnabled": true,
    "SecurityGroupIds": [
      "sg-1"
    ],
    "Status": "OPERATIONAL",
    "StatusMessage": null,
    "TargetNameServerMetricsEnabled": true
  },
  "moved_to_doh": {
    "Arn": "arn:aws:route53resolver:us-east-1:000000000000:resolver-endpoint/rslvr-IN-1c821be3",
    "CreationTime": "2027-01-02T07:26:09Z",
    "CreatorRequestId": "resolver-update-endpoint-5299089797100127709",
    "Direction": "INBOUND",
    "Dns64Enabled": false,
    "HostVPCId": "vpc-6486af06",
    "Id": "rslvr-IN-1c821be3",
    "IpAddressCount": 2,
    "Ipv6InternetAccessEnabled": false,
    "ModificationTime": "2027-01-02T07:26:09Z",
    "Name": "before",
    "OutpostArn": null,
    "PreferredInstanceType": null,
    "Protocols": [
      "DoH"
    ],
    "ResolverEndpointType": "IPV4",
    "RniEnhancedMetricsEnabled": true,
    "SecurityGroupIds": [
      "sg-1"
    ],
    "Status": "OPERATIONAL",
    "StatusMessage": null,
    "TargetNameServerMetricsEnabled": false
  },
  "refusals": {
    "delegation_doh": {
      "Status": 400,
      "Code": "InvalidParameterException"
    },
    "do53_to_doh": {
      "Status": 400,
      "Code": "InvalidRequestException"
    },
    "inbound_ipv6_access": {
      "Status": 400,
      "Code": "InvalidRequestException"
    },
    "inbound_target_metrics": {
      "Status": 400,
      "Code": "InvalidRequestException"
    },
    "ipv4_addresses": {
      "Status": 400,
      "Code": "InvalidRequestException"
    },
    "ipv6_type": {
      "Status": 400,
      "Code": "InvalidRequestException"
    },
    "name": {
      "Status": 400,
      "Code": "InvalidParameterException"
    },
    "no_protocols": {
      "Status": 400,
      "Code": "InvalidParameterException"
    },
    "outbound_dns64": {
      "Status": 400,
      "Code": "InvalidRequestException"
    },
    "outbound_fips": {
      "Status": 400,
      "Code": "InvalidParameterException"
    },
    "unknown_address": {
      "Status": 400,
      "Code": "ResourceNotFoundException"
    },
    "unknown_endpoint": {
      "Status": 400,
      "Code": "ResourceNotFoundException"
    }
  },
  "renamed": {
    "Arn": "arn:aws:route53resolver:us-east-1:000000000000:resolver-endpoint/rslvr-OU-4d7cd228",
    "CreationTime": "2027-01-02T07:26:09Z",
    "CreatorRequestId": "resolver-update-endpoint-188429800961122363",
    "Direction": "OUTBOUND",
    "Dns64Enabled": false,
    "HostVPCId": "vpc-99152835",
    "Id": "rslvr-OU-4d7cd228",
    "IpAddressCount": 2,
    "Ipv6InternetAccessEnabled": true,
    "ModificationTime": "2027-01-02T07:26:09Z",
    "Name": "renamed",
    "OutpostArn": null,
    "PreferredInstanceType": null,
    "Protocols": [
      "Do53",
      "DoH"
    ],
    "ResolverEndpointType": "DUALSTACK",
    "RniEnhancedMetricsEnabled": true,
    "SecurityGroupIds": [
      "sg-1"
    ],
    "Status": "OPERATIONAL",
    "StatusMessage": null,
    "TargetNameServerMetricsEnabled": true
  },
  "reverted": {
    "Arn": "arn:aws:route53resolver:us-east-1:000000000000:resolver-endpoint/rslvr-OU-4d7cd228",
    "CreationTime": "2027-01-02T07:26:09Z",
    "CreatorRequestId": "resolver-update-endpoint-188429800961122363",
    "Direction": "OUTBOUND",
    "Dns64Enabled": false,
    "HostVPCId": "vpc-99152835",
    "Id": "rslvr-OU-4d7cd228",
    "IpAddressCount": 2,
    "Ipv6InternetAccessEnabled": true,
    "ModificationTime": "2027-01-02T07:26:09Z",
    "Name": null,
    "OutpostArn": null,
    "PreferredInstanceType": null,
    "Protocols": [
      "Do53",
      "DoH"
    ],
    "ResolverEndpointType": "IPV4",
    "RniEnhancedMetricsEnabled": false,
    "SecurityGroupIds": [
      "sg-1"
    ],
    "Status": "OPERATIONAL",
    "StatusMessage": null,
    "TargetNameServerMetricsEnabled": true
  },
  "reverted_addresses": [
    {
      "CreationTime": "2027-01-02T07:26:09Z",
      "Ip": "10.0.1.2",
      "IpId": "rslvr-ip-b803d1a0",
      "Ipv6": null,
      "ModificationTime": "2027-01-02T07:26:09Z",
      "Status": "ATTACHED",
      "StatusMessage": null,
      "SubnetId": "subnet-1"
    },
    {
      "CreationTime": "2027-01-02T07:26:09Z",
      "Ip": "10.0.0.1",
      "IpId": "rslvr-ip-dda45d08",
      "Ipv6": null,
      "ModificationTime": "2027-01-02T07:26:09Z",
      "Status": "ATTACHED",
      "StatusMessage": null,
      "SubnetId": "subnet-1"
    }
  ],
  "updated": {
    "Arn": "arn:aws:route53resolver:us-east-1:000000000000:resolver-endpoint/rslvr-OU-4d7cd228",
    "CreationTime": "2027-01-02T07:26:09Z",
    "CreatorRequestId": "resolver-update-endpoint-188429800961122363",
    "Direction": "OUTBOUND",
    "Dns64Enabled": false,
    "HostVPCId": "vpc-99152835",
    "Id": "rslvr-OU-4d7cd228",
    "IpAddressCount": 2,
    "Ipv6InternetAccessEnabled": true,
    "ModificationTime": "2027-01-02T07:26:09Z",
    "Name": "after",
    "OutpostArn": null,
    "PreferredInstanceType": null,
    "Protocols": [
      "Do53",
      "DoH"
    ],
    "ResolverEndpointType": "DUALSTACK",
    "RniEnhancedMetricsEnabled": true,
    "SecurityGroupIds": [
      "sg-1"
    ],
    "Status": "OPERATIONAL",
    "StatusMessage": null,
    "TargetNameServerMetricsEnabled": true
  }
}