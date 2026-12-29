{
  "change": {
    "ChangeInfo": {
      "Id": "/change/CV8G9AKAEFZ7KA",
      "Status": "INSYNC",
      "SubmittedAt": "2026-12-29T02:40:15Z",
      "Comment": "every field"
    },
    "ResultMetadata": {}
  },
  "count": 8,
  "get_change": {
    "ChangeInfo": {
      "Id": "/change/CV8G9AKAEFZ7KA",
      "Status": "INSYNC",
      "SubmittedAt": "2026-12-29T02:40:15Z",
      "Comment": "every field"
    },
    "ResultMetadata": {}
  },
  "records": [
    {
      "Name": "r53-records.example.",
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
    },
    {
      "Name": "r53-records.example.",
      "Type": "SOA",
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
          "Value": "ns-1.kumo.local. hostmaster.kumo.local. 1 7200 900 1209600 86400"
        }
      ],
      "SetIdentifier": null,
      "TTL": 900,
      "TrafficPolicyInstanceId": null,
      "Weight": null
    },
    {
      "Name": "alias.r53-records.example.",
      "Type": "A",
      "AliasTarget": {
        "DNSName": "d111111abcdef8.cloudfront.net.",
        "EvaluateTargetHealth": true,
        "HostedZoneId": "Z2FDTNDATAQYW2"
      },
      "CidrRoutingConfig": null,
      "Failover": "",
      "GeoLocation": null,
      "GeoProximityLocation": null,
      "HealthCheckId": null,
      "MultiValueAnswer": null,
      "Region": "",
      "ResourceRecords": [],
      "SetIdentifier": null,
      "TTL": null,
      "TrafficPolicyInstanceId": null,
      "Weight": null
    },
    {
      "Name": "failover.r53-records.example.",
      "Type": "A",
      "AliasTarget": null,
      "CidrRoutingConfig": null,
      "Failover": "PRIMARY",
      "GeoLocation": null,
      "GeoProximityLocation": null,
      "HealthCheckId": "abcdef11-2222-3333-4444-555555fedcba",
      "MultiValueAnswer": null,
      "Region": "",
      "ResourceRecords": [
        {
          "Value": "192.0.2.5"
        }
      ],
      "SetIdentifier": "main",
      "TTL": 60,
      "TrafficPolicyInstanceId": null,
      "Weight": null
    },
    {
      "Name": "latency.r53-records.example.",
      "Type": "A",
      "AliasTarget": null,
      "CidrRoutingConfig": null,
      "Failover": "",
      "GeoLocation": null,
      "GeoProximityLocation": null,
      "HealthCheckId": null,
      "MultiValueAnswer": null,
      "Region": "ap-northeast-1",
      "ResourceRecords": [
        {
          "Value": "192.0.2.4"
        }
      ],
      "SetIdentifier": "tokyo",
      "TTL": 60,
      "TrafficPolicyInstanceId": null,
      "Weight": null
    },
    {
      "Name": "multivalue.r53-records.example.",
      "Type": "A",
      "AliasTarget": null,
      "CidrRoutingConfig": null,
      "Failover": "",
      "GeoLocation": null,
      "GeoProximityLocation": null,
      "HealthCheckId": null,
      "MultiValueAnswer": true,
      "Region": "",
      "ResourceRecords": [
        {
          "Value": "192.0.2.6"
        }
      ],
      "SetIdentifier": "one",
      "TTL": 60,
      "TrafficPolicyInstanceId": null,
      "Weight": null
    },
    {
      "Name": "plain.r53-records.example.",
      "Type": "A",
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
          "Value": "192.0.2.1"
        },
        {
          "Value": "192.0.2.2"
        }
      ],
      "SetIdentifier": null,
      "TTL": 60,
      "TrafficPolicyInstanceId": null,
      "Weight": null
    },
    {
      "Name": "weighted.r53-records.example.",
      "Type": "A",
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
          "Value": "192.0.2.3"
        }
      ],
      "SetIdentifier": "blue",
      "TTL": 60,
      "TrafficPolicyInstanceId": null,
      "Weight": 0
    }
  ]
}