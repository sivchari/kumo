{
  "after_refusals": [
    {
      "AllowedPattern": null,
      "DataType": "text",
      "Description": null,
      "KeyId": null,
      "Labels": [
        "prod",
        "n0",
        "n1",
        "n2",
        "n3",
        "n4",
        "n5",
        "n6",
        "n7",
        "n8"
      ],
      "LastModifiedDate": "2027-01-02T08:48:09.036Z",
      "LastModifiedUser": null,
      "Name": "/zz-label/param",
      "Policies": null,
      "Tier": "Standard",
      "Type": "String",
      "Value": "one",
      "Version": 1
    },
    {
      "AllowedPattern": null,
      "DataType": "text",
      "Description": null,
      "KeyId": null,
      "Labels": null,
      "LastModifiedDate": "2027-01-02T08:48:09.037Z",
      "LastModifiedUser": null,
      "Name": "/zz-label/param",
      "Policies": null,
      "Tier": "Standard",
      "Type": "String",
      "Value": "two",
      "Version": 2
    },
    {
      "AllowedPattern": null,
      "DataType": "text",
      "Description": null,
      "KeyId": null,
      "Labels": null,
      "LastModifiedDate": "2027-01-02T08:48:09.037Z",
      "LastModifiedUser": null,
      "Name": "/zz-label/param",
      "Policies": null,
      "Tier": "Standard",
      "Type": "String",
      "Value": "three",
      "Version": 3
    },
    {
      "AllowedPattern": null,
      "DataType": "text",
      "Description": null,
      "KeyId": null,
      "Labels": null,
      "LastModifiedDate": "2027-01-02T08:48:09.039Z",
      "LastModifiedUser": null,
      "Name": "/zz-label/param",
      "Policies": null,
      "Tier": "Standard",
      "Type": "String",
      "Value": "four",
      "Version": 4
    }
  ],
  "by_label": [
    {
      "ARN": "arn:aws:ssm:us-east-1:000000000000:parameter/zz-label/param",
      "DataType": "text",
      "LastModifiedDate": "2027-01-02T08:48:09.036Z",
      "Name": "/zz-label/param",
      "Selector": null,
      "SourceResult": null,
      "Type": "String",
      "Value": "one",
      "Version": 1
    }
  ],
  "full": {
    "InvalidLabels": [],
    "ParameterVersion": 1,
    "ResultMetadata": {}
  },
  "history": [
    {
      "AllowedPattern": null,
      "DataType": "text",
      "Description": null,
      "KeyId": null,
      "Labels": [
        "prod",
        "old"
      ],
      "LastModifiedDate": "2027-01-02T08:48:09.036Z",
      "LastModifiedUser": null,
      "Name": "/zz-label/param",
      "Policies": null,
      "Tier": "Standard",
      "Type": "String",
      "Value": "one",
      "Version": 1
    },
    {
      "AllowedPattern": null,
      "DataType": "text",
      "Description": null,
      "KeyId": null,
      "Labels": null,
      "LastModifiedDate": "2027-01-02T08:48:09.037Z",
      "LastModifiedUser": null,
      "Name": "/zz-label/param",
      "Policies": null,
      "Tier": "Standard",
      "Type": "String",
      "Value": "two",
      "Version": 2
    },
    {
      "AllowedPattern": null,
      "DataType": "text",
      "Description": null,
      "KeyId": null,
      "Labels": null,
      "LastModifiedDate": "2027-01-02T08:48:09.037Z",
      "LastModifiedUser": null,
      "Name": "/zz-label/param",
      "Policies": null,
      "Tier": "Standard",
      "Type": "String",
      "Value": "three",
      "Version": 3
    },
    {
      "AllowedPattern": null,
      "DataType": "text",
      "Description": null,
      "KeyId": null,
      "Labels": null,
      "LastModifiedDate": "2027-01-02T08:48:09.039Z",
      "LastModifiedUser": null,
      "Name": "/zz-label/param",
      "Policies": null,
      "Tier": "Standard",
      "Type": "String",
      "Value": "four",
      "Version": 4
    }
  ],
  "latest": {
    "InvalidLabels": [],
    "ParameterVersion": 3,
    "ResultMetadata": {}
  },
  "moved": {
    "InvalidLabels": [
      "1st",
      "aws-x",
      "SSMx",
      "sp ace"
    ],
    "ParameterVersion": 1,
    "ResultMetadata": {}
  },
  "read_old": {
    "ARN": "arn:aws:ssm:us-east-1:000000000000:parameter/zz-label/param",
    "DataType": "text",
    "LastModifiedDate": "2027-01-02T08:48:09.036Z",
    "Name": "/zz-label/param",
    "Selector": ":old",
    "SourceResult": null,
    "Type": "String",
    "Value": "one",
    "Version": 1
  },
  "read_prod": {
    "ARN": "arn:aws:ssm:us-east-1:000000000000:parameter/zz-label/param",
    "DataType": "text",
    "LastModifiedDate": "2027-01-02T08:48:09.036Z",
    "Name": "/zz-label/param",
    "Selector": ":prod",
    "SourceResult": null,
    "Type": "String",
    "Value": "one",
    "Version": 1
  },
  "unlabelled": {
    "InvalidLabels": [
      "nope"
    ],
    "RemovedLabels": [
      "old"
    ],
    "ResultMetadata": {}
  }
}