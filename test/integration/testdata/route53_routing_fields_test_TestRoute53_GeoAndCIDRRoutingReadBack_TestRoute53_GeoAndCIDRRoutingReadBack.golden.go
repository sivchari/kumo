[
  {
    "Name": "africa.r53-routing.example.",
    "Type": "A",
    "AliasTarget": null,
    "CidrRoutingConfig": null,
    "Failover": "",
    "GeoLocation": {
      "ContinentCode": "AF",
      "CountryCode": null,
      "SubdivisionCode": null
    },
    "GeoProximityLocation": null,
    "HealthCheckId": null,
    "MultiValueAnswer": null,
    "Region": "",
    "ResourceRecords": [
      {
        "Value": "192.0.2.1"
      }
    ],
    "SetIdentifier": "africa",
    "TTL": 60,
    "TrafficPolicyInstanceId": null,
    "Weight": null
  },
  {
    "Name": "elsewhere.r53-routing.example.",
    "Type": "A",
    "AliasTarget": null,
    "CidrRoutingConfig": null,
    "Failover": "",
    "GeoLocation": {
      "ContinentCode": null,
      "CountryCode": "*",
      "SubdivisionCode": null
    },
    "GeoProximityLocation": null,
    "HealthCheckId": null,
    "MultiValueAnswer": null,
    "Region": "",
    "ResourceRecords": [
      {
        "Value": "192.0.2.1"
      }
    ],
    "SetIdentifier": "elsewhere",
    "TTL": 60,
    "TrafficPolicyInstanceId": null,
    "Weight": null
  },
  {
    "Name": "local.r53-routing.example.",
    "Type": "A",
    "AliasTarget": null,
    "CidrRoutingConfig": null,
    "Failover": "",
    "GeoLocation": null,
    "GeoProximityLocation": {
      "AWSRegion": null,
      "Bias": null,
      "Coordinates": null,
      "LocalZoneGroup": "us-west-2-lax-1"
    },
    "HealthCheckId": null,
    "MultiValueAnswer": null,
    "Region": "",
    "ResourceRecords": [
      {
        "Value": "192.0.2.1"
      }
    ],
    "SetIdentifier": "local",
    "TTL": 60,
    "TrafficPolicyInstanceId": null,
    "Weight": null
  },
  {
    "Name": "office.r53-routing.example.",
    "Type": "A",
    "AliasTarget": null,
    "CidrRoutingConfig": {
      "CollectionId": "c8c02a84-1111-2222-3333-000000000000",
      "LocationName": "office"
    },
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
    "SetIdentifier": "office",
    "TTL": 60,
    "TrafficPolicyInstanceId": null,
    "Weight": null
  },
  {
    "Name": "other.r53-routing.example.",
    "Type": "A",
    "AliasTarget": null,
    "CidrRoutingConfig": {
      "CollectionId": "c8c02a84-1111-2222-3333-000000000000",
      "LocationName": "*"
    },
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
    "SetIdentifier": "other",
    "TTL": 60,
    "TrafficPolicyInstanceId": null,
    "Weight": null
  },
  {
    "Name": "place.r53-routing.example.",
    "Type": "A",
    "AliasTarget": null,
    "CidrRoutingConfig": null,
    "Failover": "",
    "GeoLocation": null,
    "GeoProximityLocation": {
      "AWSRegion": null,
      "Bias": -5,
      "Coordinates": {
        "Latitude": "35.68",
        "Longitude": "139.76"
      },
      "LocalZoneGroup": null
    },
    "HealthCheckId": null,
    "MultiValueAnswer": null,
    "Region": "",
    "ResourceRecords": [
      {
        "Value": "192.0.2.1"
      }
    ],
    "SetIdentifier": "place",
    "TTL": 60,
    "TrafficPolicyInstanceId": null,
    "Weight": null
  },
  {
    "Name": "region.r53-routing.example.",
    "Type": "A",
    "AliasTarget": null,
    "CidrRoutingConfig": null,
    "Failover": "",
    "GeoLocation": null,
    "GeoProximityLocation": {
      "AWSRegion": "us-east-1",
      "Bias": 10,
      "Coordinates": null,
      "LocalZoneGroup": null
    },
    "HealthCheckId": null,
    "MultiValueAnswer": null,
    "Region": "",
    "ResourceRecords": [
      {
        "Value": "192.0.2.1"
      }
    ],
    "SetIdentifier": "region",
    "TTL": 60,
    "TrafficPolicyInstanceId": null,
    "Weight": null
  },
  {
    "Name": "washington.r53-routing.example.",
    "Type": "A",
    "AliasTarget": null,
    "CidrRoutingConfig": null,
    "Failover": "",
    "GeoLocation": {
      "ContinentCode": null,
      "CountryCode": "US",
      "SubdivisionCode": "WA"
    },
    "GeoProximityLocation": null,
    "HealthCheckId": null,
    "MultiValueAnswer": null,
    "Region": "",
    "ResourceRecords": [
      {
        "Value": "192.0.2.1"
      }
    ],
    "SetIdentifier": "washington",
    "TTL": 60,
    "TrafficPolicyInstanceId": null,
    "Weight": null
  }
]