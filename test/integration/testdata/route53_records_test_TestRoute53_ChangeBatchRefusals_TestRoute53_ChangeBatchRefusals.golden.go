{
  "count": 4,
  "records": [
    {
      "Name": "api.r53-batch.example.",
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
        }
      ],
      "SetIdentifier": null,
      "TTL": 300,
      "TrafficPolicyInstanceId": null,
      "Weight": null
    },
    {
      "Name": "www.r53-batch.example.",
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
        }
      ],
      "SetIdentifier": null,
      "TTL": 300,
      "TrafficPolicyInstanceId": null,
      "Weight": null
    }
  ],
  "refusals": {
    "create_unlisted_type": {
      "Status": 400,
      "Code": "InvalidInput"
    },
    "delete_apex_ns": {
      "Status": 400,
      "Code": "InvalidChangeBatch"
    },
    "delete_apex_soa": {
      "Status": 400,
      "Code": "InvalidChangeBatch"
    },
    "delete_missing": {
      "Status": 400,
      "Code": "InvalidChangeBatch"
    },
    "duplicate_after_delete": {
      "Status": 400,
      "Code": "InvalidChangeBatch"
    },
    "duplicate_after_upsert": {
      "Status": 400,
      "Code": "InvalidChangeBatch"
    },
    "no_changes": {
      "Status": 400,
      "Code": "InvalidInput"
    },
    "unknown_action": {
      "Status": 400,
      "Code": "InvalidInput"
    },
    "unknown_zone": {
      "Status": 404,
      "Code": "NoSuchHostedZone"
    },
    "upsert_unlisted_type": {
      "Status": 400,
      "Code": "InvalidInput"
    }
  }
}