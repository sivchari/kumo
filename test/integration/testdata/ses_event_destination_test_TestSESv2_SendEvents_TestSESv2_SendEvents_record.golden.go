{
  "eventType": "Send",
  "mail": {
    "commonHeaders": {
      "from": [
        "events@send.sesv2.example.com"
      ],
      "subject": "event subject",
      "to": [
        "to@example.com"
      ]
    },
    "destination": [
      "to@example.com"
    ],
    "headers": [
      {
        "name": "From",
        "value": "events@send.sesv2.example.com"
      },
      {
        "name": "To",
        "value": "to@example.com"
      },
      {
        "name": "Subject",
        "value": "event subject"
      }
    ],
    "headersTruncated": false,
    "sendingAccountId": "000000000000",
    "source": "events@send.sesv2.example.com",
    "sourceArn": "arn:aws:ses:us-east-1:000000000000:identity/events@send.sesv2.example.com",
    "tags": {
      "kind": [
        "welcome"
      ],
      "ses:configuration-set": [
        "sesv2-send-events"
      ],
      "ses:from-domain": [
        "send.sesv2.example.com"
      ]
    }
  },
  "send": {}
}