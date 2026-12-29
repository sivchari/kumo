{
  "deleted": [
    "r53-names.example. NS",
    "r53-names.example. SOA",
    "new.r53-names.example. A",
    "www.r53-names.example. TXT"
  ],
  "refusal_duplicate": {
    "Status": 400,
    "Code": "InvalidChangeBatch"
  },
  "upserted": [
    {
      "Name": "new.r53-names.example.",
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
      "SetIdentifier": null,
      "TTL": 300,
      "TrafficPolicyInstanceId": null,
      "Weight": null
    },
    {
      "Name": "www.r53-names.example.",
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
          "Value": "192.0.2.2"
        }
      ],
      "SetIdentifier": null,
      "TTL": 600,
      "TrafficPolicyInstanceId": null,
      "Weight": null
    },
    {
      "Name": "www.r53-names.example.",
      "Type": "TXT",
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
          "Value": "\"text\""
        }
      ],
      "SetIdentifier": null,
      "TTL": 300,
      "TrafficPolicyInstanceId": null,
      "Weight": null
    }
  ]
}