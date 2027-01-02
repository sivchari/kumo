{
  "Attachments": [
    {
      "ContentDescription": "a note",
      "ContentDisposition": "ATTACHMENT",
      "ContentId": "note-1",
      "ContentTransferEncoding": "BASE64",
      "ContentType": "text/plain",
      "FileName": "note.txt",
      "RawContent": "YXR0YWNoZWQ="
    }
  ],
  "Body": "Text body",
  "Destination": {
    "ToAddresses": [
      "to@example.com"
    ]
  },
  "EmailTags": [
    {
      "Name": "campaign",
      "Value": "spring"
    }
  ],
  "FeedbackForwardingEmailAddress": "bounce@example.com",
  "FromEmailAddress": "envelope@sesv2.example.com",
  "FromEmailAddressIdentityArn": "arn:aws:ses:us-east-1:000000000000:identity/example.com",
  "Headers": [
    {
      "Name": "List-Unsubscribe",
      "Value": "\u003chttps://example.com/u\u003e"
    },
    {
      "Name": "X-Trace",
      "Value": "abc"
    }
  ],
  "ListManagementOptions": {
    "ContactListName": "list",
    "TopicName": "news"
  },
  "ReplyToAddresses": [
    "reply@example.com",
    "reply2@example.com"
  ],
  "Subject": "Subject"
}