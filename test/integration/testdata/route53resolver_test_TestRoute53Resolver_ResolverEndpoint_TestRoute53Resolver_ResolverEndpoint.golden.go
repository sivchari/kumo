{
  "create": {
    "Arn": "arn:aws:route53resolver:us-east-1:000000000000:resolver-endpoint/rslvr-OU-f72bef72",
    "CreationTime": "2026-12-29T02:41:06Z",
    "CreatorRequestId": "resolver-endpoint-2302757671373134517",
    "Direction": "OUTBOUND",
    "HostVPCId": "vpc-e6713eec",
    "Id": "rslvr-OU-f72bef72",
    "IpAddressCount": 2,
    "ModificationTime": "2026-12-29T02:41:06Z",
    "Name": "full",
    "OutpostArn": "arn:aws:outposts:us-east-1:000000000000:outpost/op-1",
    "PreferredInstanceType": "m5.large",
    "Protocols": [
      "DoH"
    ],
    "ResolverEndpointType": "DUALSTACK",
    "Dns64Enabled": false,
    "Ipv6InternetAccessEnabled": false,
    "RniEnhancedMetricsEnabled": false,
    "SecurityGroupIds": [
      "sg-1",
      "sg-2"
    ],
    "Status": "OPERATIONAL",
    "StatusMessage": null,
    "TargetNameServerMetricsEnabled": false
  },
  "delete": "DELETING",
  "get": {
    "Arn": "arn:aws:route53resolver:us-east-1:000000000000:resolver-endpoint/rslvr-OU-f72bef72",
    "CreationTime": "2026-12-29T02:41:06Z",
    "CreatorRequestId": "resolver-endpoint-2302757671373134517",
    "Direction": "OUTBOUND",
    "HostVPCId": "vpc-e6713eec",
    "Id": "rslvr-OU-f72bef72",
    "IpAddressCount": 2,
    "ModificationTime": "2026-12-29T02:41:06Z",
    "Name": "full",
    "OutpostArn": "arn:aws:outposts:us-east-1:000000000000:outpost/op-1",
    "PreferredInstanceType": "m5.large",
    "Protocols": [
      "DoH"
    ],
    "ResolverEndpointType": "DUALSTACK",
    "Dns64Enabled": false,
    "Ipv6InternetAccessEnabled": false,
    "RniEnhancedMetricsEnabled": false,
    "SecurityGroupIds": [
      "sg-1",
      "sg-2"
    ],
    "Status": "OPERATIONAL",
    "StatusMessage": null,
    "TargetNameServerMetricsEnabled": false
  },
  "listed": [
    {
      "Arn": "arn:aws:route53resolver:us-east-1:000000000000:resolver-endpoint/rslvr-OU-f72bef72",
      "CreationTime": "2026-12-29T02:41:06Z",
      "CreatorRequestId": "resolver-endpoint-2302757671373134517",
      "Direction": "OUTBOUND",
      "HostVPCId": "vpc-e6713eec",
      "Id": "rslvr-OU-f72bef72",
      "IpAddressCount": 2,
      "ModificationTime": "2026-12-29T02:41:06Z",
      "Name": "full",
      "OutpostArn": "arn:aws:outposts:us-east-1:000000000000:outpost/op-1",
      "PreferredInstanceType": "m5.large",
      "Protocols": [
        "DoH"
      ],
      "ResolverEndpointType": "DUALSTACK",
      "Dns64Enabled": false,
      "Ipv6InternetAccessEnabled": false,
      "RniEnhancedMetricsEnabled": false,
      "SecurityGroupIds": [
        "sg-1",
        "sg-2"
      ],
      "Status": "OPERATIONAL",
      "StatusMessage": null,
      "TargetNameServerMetricsEnabled": false
    },
    {
      "Arn": "arn:aws:route53resolver:us-east-1:000000000000:resolver-endpoint/rslvr-IN-3cda5d93",
      "CreationTime": "2026-12-29T02:41:06Z",
      "CreatorRequestId": "resolver-endpoint-4645049455577631376",
      "Direction": "INBOUND",
      "HostVPCId": "vpc-4428ca94",
      "Id": "rslvr-IN-3cda5d93",
      "IpAddressCount": 2,
      "ModificationTime": "2026-12-29T02:41:06Z",
      "Name": "plain",
      "OutpostArn": null,
      "PreferredInstanceType": null,
      "Protocols": [
        "Do53"
      ],
      "ResolverEndpointType": "IPV4",
      "Dns64Enabled": false,
      "Ipv6InternetAccessEnabled": false,
      "RniEnhancedMetricsEnabled": false,
      "SecurityGroupIds": [
        "sg-1"
      ],
      "Status": "OPERATIONAL",
      "StatusMessage": null,
      "TargetNameServerMetricsEnabled": false
    }
  ],
  "refusal_delete_again": {
    "Status": 400,
    "Code": "ResourceNotFoundException"
  },
  "refusal_get_deleted": {
    "Status": 400,
    "Code": "ResourceNotFoundException"
  },
  "refusal_no_request_id": {
    "Status": 400,
    "Code": "InvalidParameterException"
  }
}