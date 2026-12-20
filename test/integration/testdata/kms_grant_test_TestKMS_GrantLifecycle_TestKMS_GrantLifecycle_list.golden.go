{
  "Grants": [
    {
      "Constraints": {
        "EncryptionContextEquals": null,
        "EncryptionContextSubset": {
          "purpose": "lifecycle"
        }
      },
      "CreationDate": "2026-12-20T08:59:45Z",
      "GrantId": "2aa1632c3bf8c8a242dd7bc069cfc5c2185faa5ee21221784b833d92c03e6e35",
      "GranteePrincipal": "arn:aws:iam::123456789012:role/kumo-grantee",
      "IssuingAccount": "arn:aws:iam::000000000000:root",
      "KeyId": "arn:aws:kms:us-east-1:000000000000:key/f22b3a80-ed72-4326-84f7-05379fe4eb58",
      "Name": "kumo-grant-lifecycle",
      "Operations": [
        "Decrypt",
        "Encrypt",
        "GenerateDataKey"
      ],
      "RetiringPrincipal": "arn:aws:iam::123456789012:user/kumo-retiring"
    }
  ],
  "NextMarker": null,
  "Truncated": false,
  "ResultMetadata": {}
}