{
  "Attachments": [
    {
      "FileName": "terms.txt",
      "RawContent": "dGVybXM="
    }
  ],
  "Body": "Welcome Default!",
  "Destination": {
    "ToAddresses": [
      "own@example.com"
    ]
  },
  "EmailTags": [
    {
      "Name": "kept",
      "Value": "default"
    },
    {
      "Name": "replaced",
      "Value": "entry"
    },
    {
      "Name": "added",
      "Value": "entry"
    }
  ],
  "FromEmailAddress": "bulk-envelope@sesv2.example.com",
  "HTMLBody": "\u003cp\u003eDefault\u003c/p\u003e",
  "Headers": [
    {
      "Name": "X-Kept",
      "Value": "default"
    },
    {
      "Name": "x-replaced",
      "Value": "entry"
    },
    {
      "Name": "X-Added",
      "Value": "entry"
    }
  ],
  "ReplyToAddresses": [
    "reply@example.com"
  ],
  "Subject": "Hello Default",
  "TemplateData": "{\"contact\":{\"name\":\"Default\"}}",
  "TemplateName": "sesv2-bulk-envelope"
}