{
  "chain_has_self": {
    "Code": "InvalidRequestException",
    "HTTPStatus": 400
  },
  "no_chain": {
    "Code": "InvalidRequestException",
    "HTTPStatus": 400
  },
  "not_pem": {
    "Code": "MalformedCertificateException",
    "HTTPStatus": 400
  },
  "other_key": {
    "Code": "MalformedCertificateException",
    "HTTPStatus": 400
  },
  "root_signed_by_another": {
    "Code": "InvalidRequestException",
    "HTTPStatus": 400
  },
  "self_signed": {
    "Code": "MalformedCertificateException",
    "HTTPStatus": 400
  },
  "unrelated_chain": {
    "Code": "CertificateMismatchException",
    "HTTPStatus": 400
  }
}