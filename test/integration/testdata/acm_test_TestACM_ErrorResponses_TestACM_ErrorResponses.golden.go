[
  {
    "Case": "DescribeCertificate unknown ARN",
    "Error": {
      "Code": "ResourceNotFoundException",
      "HTTPStatus": 400
    }
  },
  {
    "Case": "DescribeCertificate empty ARN",
    "Error": {
      "Code": "ValidationException",
      "HTTPStatus": 400
    }
  },
  {
    "Case": "GetCertificate unknown ARN",
    "Error": {
      "Code": "ResourceNotFoundException",
      "HTTPStatus": 400
    }
  },
  {
    "Case": "GetCertificate empty ARN",
    "Error": {
      "Code": "ValidationException",
      "HTTPStatus": 400
    }
  },
  {
    "Case": "GetCertificate pending certificate",
    "Error": {
      "Code": "RequestInProgressException",
      "HTTPStatus": 400
    }
  },
  {
    "Case": "DeleteCertificate unknown ARN",
    "Error": {
      "Code": "ResourceNotFoundException",
      "HTTPStatus": 400
    }
  },
  {
    "Case": "DeleteCertificate empty ARN",
    "Error": {
      "Code": "ValidationException",
      "HTTPStatus": 400
    }
  },
  {
    "Case": "ListTagsForCertificate unknown ARN",
    "Error": {
      "Code": "ResourceNotFoundException",
      "HTTPStatus": 400
    }
  },
  {
    "Case": "ListTagsForCertificate empty ARN",
    "Error": {
      "Code": "ValidationException",
      "HTTPStatus": 400
    }
  },
  {
    "Case": "AddTagsToCertificate unknown ARN",
    "Error": {
      "Code": "ResourceNotFoundException",
      "HTTPStatus": 400
    }
  },
  {
    "Case": "AddTagsToCertificate empty tags",
    "Error": {
      "Code": "ValidationException",
      "HTTPStatus": 400
    }
  },
  {
    "Case": "RemoveTagsFromCertificate unknown ARN",
    "Error": {
      "Code": "ResourceNotFoundException",
      "HTTPStatus": 400
    }
  },
  {
    "Case": "RemoveTagsFromCertificate empty tags",
    "Error": {
      "Code": "ValidationException",
      "HTTPStatus": 400
    }
  },
  {
    "Case": "RequestCertificate empty DomainName",
    "Error": {
      "Code": "ValidationException",
      "HTTPStatus": 400
    }
  },
  {
    "Case": "ImportCertificate empty certificate",
    "Error": {
      "Code": "ValidationException",
      "HTTPStatus": 400
    }
  },
  {
    "Case": "ImportCertificate empty private key",
    "Error": {
      "Code": "ValidationException",
      "HTTPStatus": 400
    }
  },
  {
    "Case": "DescribeCertificate not an ARN",
    "Error": {
      "Code": "ValidationException",
      "HTTPStatus": 400
    }
  },
  {
    "Case": "DescribeCertificate ARN of no certificate",
    "Error": {
      "Code": "InvalidArnException",
      "HTTPStatus": 400
    }
  },
  {
    "Case": "ListCertificates unknown status",
    "Error": {
      "Code": "ValidationException",
      "HTTPStatus": 400
    }
  }
]