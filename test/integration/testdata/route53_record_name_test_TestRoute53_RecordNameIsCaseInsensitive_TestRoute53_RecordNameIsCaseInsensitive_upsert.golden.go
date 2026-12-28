[
  {
    "AliasTarget": null,
    "CidrRoutingConfig": null,
    "Failover": "",
    "GeoLocation": null,
    "GeoProximityLocation": null,
    "HealthCheckId": null,
    "MultiValueAnswer": null,
    "Name": "{zone}.",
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
    "Type": "NS",
    "Weight": null
  },
  {
    "AliasTarget": null,
    "CidrRoutingConfig": null,
    "Failover": "",
    "GeoLocation": null,
    "GeoProximityLocation": null,
    "HealthCheckId": null,
    "MultiValueAnswer": null,
    "Name": "{zone}.",
    "Region": "",
    "ResourceRecords": [
      {
        "Value": "ns-1.kumo.local. hostmaster.kumo.local. 1 7200 900 1209600 86400"
      }
    ],
    "SetIdentifier": null,
    "TTL": 900,
    "TrafficPolicyInstanceId": null,
    "Type": "SOA",
    "Weight": null
  },
  {
    "AliasTarget": null,
    "CidrRoutingConfig": null,
    "Failover": "",
    "GeoLocation": null,
    "GeoProximityLocation": null,
    "HealthCheckId": null,
    "MultiValueAnswer": null,
    "Name": "www.{zone}.",
    "Region": "",
    "ResourceRecords": [
      {
        "Value": "192.0.2.2"
      }
    ],
    "SetIdentifier": null,
    "TTL": 600,
    "TrafficPolicyInstanceId": null,
    "Type": "A",
    "Weight": null
  }
]