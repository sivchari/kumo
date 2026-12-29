{
  "InstanceProfiles": [
    {
      "Arn": "arn:aws:iam::000000000000:instance-profile/iam-profile/iam-profile-b",
      "CreateDate": "2026-12-29T02:43:40.626668Z",
      "InstanceProfileId": "AIPBE8066D4B7B94F479",
      "InstanceProfileName": "iam-profile-b",
      "Path": "/iam-profile/",
      "Roles": [
        {
          "Arn": "arn:aws:iam::000000000000:role/iam-profile-role",
          "CreateDate": "2026-12-29T02:43:40.626401Z",
          "Path": "/",
          "RoleId": "AROAB035A20D74C041DF9",
          "RoleName": "iam-profile-role",
          "AssumeRolePolicyDocument": "%7B%22Version%22%3A%20%222012-10-17%22%2C%20%22Statement%22%3A%20%5B%7B%22Effect%22%3A%20%22Allow%22%2C%20%22Principal%22%3A%20%7B%22Service%22%3A%20%22ec2.amazonaws.com%22%7D%2C%20%22Action%22%3A%20%22sts%3AAssumeRole%22%2C%20%22Condition%22%3A%20%7B%22StringEquals%22%3A%20%7B%22sts%3AExternalId%22%3A%20%22a%2Bb%2Fc%22%7D%7D%7D%5D%7D",
          "Description": null,
          "MaxSessionDuration": 3600,
          "PermissionsBoundary": null,
          "RoleLastUsed": null,
          "Tags": []
        }
      ],
      "Tags": []
    }
  ],
  "IsTruncated": false,
  "Marker": null,
  "ResultMetadata": {}
}