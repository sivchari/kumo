{
  "associate": {
    "ChangeInfo": {
      "Id": "/change/CQT3QN78AOCSPK",
      "Status": "INSYNC",
      "SubmittedAt": "2026-12-28T12:10:58Z",
      "Comment": "second"
    },
    "ResultMetadata": {}
  },
  "create": {
    "ChangeInfo": {
      "Id": "/change/CPNT4C8FV5E8WJ",
      "Status": "INSYNC",
      "SubmittedAt": "2026-12-28T12:10:58Z",
      "Comment": null
    },
    "DelegationSet": null,
    "HostedZone": {
      "CallerReference": "zz-vpcs-21452129349088039",
      "Id": "/hostedzone/ZXUFWLLSTC155X",
      "Name": "zz-vpcs.example.",
      "Config": {
        "Comment": null,
        "PrivateZone": true
      },
      "Features": null,
      "LinkedService": null,
      "ResourceRecordSetCount": 2
    },
    "Location": "https://route53.amazonaws.com/2013-04-01/hostedzone/ZXUFWLLSTC155X",
    "VPC": {
      "VPCId": "vpc-zz-first",
      "VPCRegion": "us-east-1"
    },
    "ResultMetadata": {}
  },
  "get": {
    "HostedZone": {
      "CallerReference": "zz-vpcs-21452129349088039",
      "Id": "/hostedzone/ZXUFWLLSTC155X",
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
        "HostedZoneId": "ZXUFWLLSTC155X",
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
    "Code": "ConflictingDomainExists",
    "Message": "The VPC is already associated with another hosted zone that has the same name."
  },
  "refusal_associate_no_region": {
    "Code": "InvalidInput",
    "Message": "A VPC needs a VPCId and a VPCRegion."
  },
  "refusal_associate_public": {
    "Code": "PublicZoneVPCAssociation",
    "Message": "Amazon Route 53 doesn't support associating a VPC with a public hosted zone."
  },
  "refusal_conflict": {
    "Code": "ConflictingDomainExists",
    "Message": "The VPC is already associated with another hosted zone that has the same name."
  },
  "refusal_last": {
    "Code": "LastVPCAssociation",
    "Message": "Amazon Route 53 doesn't support disassociating the last VPC from a hosted zone."
  },
  "refusal_no_region": {
    "Code": "InvalidInput",
    "Message": "A VPC needs a VPCId and a VPCRegion."
  },
  "refusal_unknown": {
    "Code": "VPCAssociationNotFound",
    "Message": "The specified VPC and hosted zone are not currently associated."
  }
}