{
  "after_disassociate": [
    {
      "VPCId": "vpc-zz-second",
      "VPCRegion": "us-east-1"
    }
  ],
  "associate": {
    "ChangeInfo": {
      "Id": "/change/C287DLY0841C95",
      "Status": "INSYNC",
      "SubmittedAt": "2026-12-29T02:40:15Z",
      "Comment": "second"
    },
    "ResultMetadata": {}
  },
  "create": {
    "ChangeInfo": {
      "Id": "/change/C5FHM6L17O5XHZ",
      "Status": "INSYNC",
      "SubmittedAt": "2026-12-29T02:40:15Z",
      "Comment": null
    },
    "DelegationSet": null,
    "HostedZone": {
      "CallerReference": "zz-vpcs-3976797171170388881",
      "Id": "/hostedzone/ZTBQTLWF2F8YJQ",
      "Name": "zz-vpcs.example.",
      "Config": {
        "Comment": null,
        "PrivateZone": true
      },
      "Features": null,
      "LinkedService": null,
      "ResourceRecordSetCount": 2
    },
    "Location": "https://route53.amazonaws.com/2013-04-01/hostedzone/ZTBQTLWF2F8YJQ",
    "VPC": {
      "VPCId": "vpc-zz-first",
      "VPCRegion": "us-east-1"
    },
    "ResultMetadata": {}
  },
  "get": {
    "HostedZone": {
      "CallerReference": "zz-vpcs-3976797171170388881",
      "Id": "/hostedzone/ZTBQTLWF2F8YJQ",
      "Name": "zz-vpcs.example.",
      "Config": {
        "Comment": null,
        "PrivateZone": true
      },
      "Features": null,
      "LinkedService": null,
      "ResourceRecordSetCount": 2
    },
    "DelegationSet": null,
    "VPCs": [
      {
        "VPCId": "vpc-zz-first",
        "VPCRegion": "us-east-1"
      },
      {
        "VPCId": "vpc-zz-second",
        "VPCRegion": "us-east-1"
      }
    ],
    "ResultMetadata": {}
  },
  "listByVPC": {
    "HostedZoneSummaries": [
      {
        "HostedZoneId": "ZTBQTLWF2F8YJQ",
        "Name": "zz-vpcs.example.",
        "Owner": {
          "OwningAccount": "000000000000",
          "OwningService": null
        }
      }
    ],
    "MaxItems": 100,
    "NextToken": null,
    "ResultMetadata": {}
  },
  "nameServers": [
    {
      "Name": "zz-vpcs.example.",
      "Type": "NS",
      "AliasTarget": null,
      "CidrRoutingConfig": null,
      "Failover": "",
      "GeoLocation": null,
      "GeoProximityLocation": null,
      "HealthCheckId": null,
      "MultiValueAnswer": null,
      "Region": "",
      "ResourceRecords": [
        {
          "Value": "ns-1.kumo.local."
        },
        {
          "Value": "ns-2.kumo.local."
        },
        {
          "Value": "ns-3.kumo.local."
        },
        {
          "Value": "ns-4.kumo.local."
        }
      ],
      "SetIdentifier": null,
      "TTL": 172800,
      "TrafficPolicyInstanceId": null,
      "Weight": null
    }
  ],
  "refusal_associate_conflict": {
    "Status": 400,
    "Code": "ConflictingDomainExists"
  },
  "refusal_associate_no_region": {
    "Status": 400,
    "Code": "InvalidInput"
  },
  "refusal_associate_public": {
    "Status": 400,
    "Code": "PublicZoneVPCAssociation"
  },
  "refusal_conflict": {
    "Status": 400,
    "Code": "ConflictingDomainExists"
  },
  "refusal_last": {
    "Status": 400,
    "Code": "LastVPCAssociation"
  },
  "refusal_no_region": {
    "Status": 400,
    "Code": "InvalidInput"
  },
  "refusal_unknown": {
    "Status": 404,
    "Code": "VPCAssociationNotFound"
  }
}