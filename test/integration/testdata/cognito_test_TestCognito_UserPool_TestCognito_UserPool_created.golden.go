{
  "UserPool": {
    "AccountRecoverySetting": {
      "RecoveryMechanisms": [
        {
          "Name": "verified_email",
          "Priority": 1
        }
      ]
    },
    "AdminCreateUserConfig": {
      "AllowAdminCreateUserOnly": true,
      "InviteMessageTemplate": null,
      "UnusedAccountValidityDays": 0
    },
    "AliasAttributes": [],
    "Arn": "arn:aws:cognito-idp:us-east-1:000000000000:userpool/us-east-1_435efd192",
    "AutoVerifiedAttributes": [
      "email"
    ],
    "CreationDate": "2027-01-02T06:51:25Z",
    "CustomDomain": null,
    "DeletionProtection": "INACTIVE",
    "DeviceConfiguration": null,
    "Domain": null,
    "EmailConfiguration": {
      "ConfigurationSet": null,
      "EmailSendingAccount": "DEVELOPER",
      "From": null,
      "ReplyToEmailAddress": "reply@example.com",
      "SourceArn": "arn:aws:ses:us-east-1:000000000000:identity/from@example.com"
    },
    "EmailConfigurationFailure": null,
    "EmailVerificationMessage": null,
    "EmailVerificationSubject": null,
    "EstimatedNumberOfUsers": 0,
    "Id": "us-east-1_435efd192",
    "LambdaConfig": {
      "CreateAuthChallenge": null,
      "CustomEmailSender": null,
      "CustomMessage": null,
      "CustomSMSSender": null,
      "DefineAuthChallenge": null,
      "InboundFederation": null,
      "KMSKeyID": null,
      "PostAuthentication": null,
      "PostConfirmation": "arn:aws:lambda:us-east-1:000000000000:function:post-confirmation",
      "PreAuthentication": null,
      "PreSignUp": "arn:aws:lambda:us-east-1:000000000000:function:pre-sign-up",
      "PreTokenGeneration": "arn:aws:lambda:us-east-1:000000000000:function:pre-token",
      "PreTokenGenerationConfig": null,
      "UserMigration": null,
      "VerifyAuthChallengeResponse": null
    },
    "LastModifiedDate": "2027-01-02T06:51:25Z",
    "MfaConfiguration": "OPTIONAL",
    "Name": "test-configured-pool",
    "Policies": {
      "PasswordPolicy": {
        "MinimumLength": 10,
        "PasswordHistorySize": null,
        "RequireLowercase": false,
        "RequireNumbers": true,
        "RequireSymbols": false,
        "RequireUppercase": true,
        "TemporaryPasswordValidityDays": 3
      },
      "SignInPolicy": null
    },
    "SchemaAttributes": [
      {
        "AttributeDataType": "String",
        "DeveloperOnlyAttribute": false,
        "Mutable": false,
        "Name": "sub",
        "NumberAttributeConstraints": null,
        "Required": true,
        "StringAttributeConstraints": {
          "MaxLength": "2048",
          "MinLength": "1"
        }
      },
      {
        "AttributeDataType": "String",
        "DeveloperOnlyAttribute": false,
        "Mutable": true,
        "Name": "name",
        "NumberAttributeConstraints": null,
        "Required": false,
        "StringAttributeConstraints": {
          "MaxLength": "2048",
          "MinLength": "0"
        }
      },
      {
        "AttributeDataType": "String",
        "DeveloperOnlyAttribute": false,
        "Mutable": true,
        "Name": "email",
        "NumberAttributeConstraints": null,
        "Required": false,
        "StringAttributeConstraints": {
          "MaxLength": "2048",
          "MinLength": "0"
        }
      }
    ],
    "SmsAuthenticationMessage": null,
    "SmsConfiguration": null,
    "SmsConfigurationFailure": null,
    "SmsVerificationMessage": null,
    "Status": "Enabled",
    "UserAttributeUpdateSettings": null,
    "UserPoolAddOns": null,
    "UserPoolTags": {},
    "UserPoolTier": "ESSENTIALS",
    "UsernameAttributes": [
      "email"
    ],
    "UsernameConfiguration": null,
    "VerificationMessageTemplate": {
      "DefaultEmailOption": "CONFIRM_WITH_CODE",
      "EmailMessage": null,
      "EmailMessageByLink": null,
      "EmailSubject": null,
      "EmailSubjectByLink": null,
      "SmsMessage": null
    }
  },
  "ResultMetadata": {}
}