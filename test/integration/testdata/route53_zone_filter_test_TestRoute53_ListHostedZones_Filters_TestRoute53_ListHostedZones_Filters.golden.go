{
  "private": [
    "private.zz-type.example.",
    "vpc.zz-type.example."
  ],
  "refusal_delegation_set": {
    "Code": "NoSuchDelegationSet",
    "Message": "A reusable delegation set with the specified ID does not exist."
  },
  "refusal_type": {
    "Code": "InvalidInput",
    "Message": "The hosted zone type must be PrivateHostedZone."
  },
  "vpc_zone_records": [
    {
      "Name": "vpc.zz-type.example.",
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
      "Name": "vpc.zz-type.example.",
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
    }
  ]
}