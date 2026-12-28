{
  "delete 0 imageIds": "InvalidParameterException: imageIds must hold between 1 and 100 identifiers",
  "delete 100 imageIds": "ok",
  "delete 101 imageIds": "InvalidParameterException: imageIds must hold between 1 and 100 identifiers",
  "get 0 acceptedMediaTypes": "InvalidParameterException: acceptedMediaTypes must hold between 1 and 100 media types",
  "get 0 imageIds": "InvalidParameterException: imageIds must hold between 1 and 100 identifiers",
  "get 100 acceptedMediaTypes": "ok",
  "get 100 imageIds": "ok",
  "get 101 acceptedMediaTypes": "InvalidParameterException: acceptedMediaTypes must hold between 1 and 100 media types",
  "get 101 imageIds": "InvalidParameterException: imageIds must hold between 1 and 100 identifiers",
  "manifests of another type": [
    "{\"schemaVersion\":2,\"name\":\"first\"}"
  ]
}