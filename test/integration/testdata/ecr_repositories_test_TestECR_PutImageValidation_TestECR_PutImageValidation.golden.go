{
  "4194304 bytes": "ok",
  "4194305 bytes": "InvalidParameterException 400: Invalid parameter at 'imageManifest' failed to satisfy constraint: 'must have 1 to 4194304 characters'",
  "a JSON array": "InvalidParameterException 400: Invalid parameter at 'imageManifest' failed to satisfy constraint: 'Invalid JSON syntax'",
  "empty manifest": "InvalidParameterException 400: Invalid parameter at 'imageManifest' failed to satisfy constraint: 'must have 1 to 4194304 characters'",
  "images": 5,
  "index of a missing one": "ReferencedImagesNotFoundException 400: The manifest list is referencing an image that does not exist.",
  "index of one of two": "ReferencedImagesNotFoundException 400: The manifest list is referencing an image that does not exist.",
  "index of the held image": "ok",
  "layers of a wrong type": "InvalidParameterException 400: Invalid parameter at 'imageManifest' failed to satisfy constraint: 'Invalid JSON syntax'",
  "not JSON": "InvalidParameterException 400: Invalid parameter at 'imageManifest' failed to satisfy constraint: 'Invalid JSON syntax'",
  "null": "InvalidParameterException 400: Invalid parameter at 'imageManifest' failed to satisfy constraint: 'Invalid JSON syntax'",
  "tag of 300 characters": "ok",
  "tag of 301 characters": "InvalidParameterException 400: Invalid parameter at 'imageTag' failed to satisfy constraint: 'must satisfy regular expression '^[a-zA-Z0-9\\-_.]{1,300}$''",
  "tag of every character": "ok",
  "tag with a slash": "InvalidParameterException 400: Invalid parameter at 'imageTag' failed to satisfy constraint: 'must satisfy regular expression '^[a-zA-Z0-9\\-_.]{1,300}$''",
  "tag with a space": "InvalidParameterException 400: Invalid parameter at 'imageTag' failed to satisfy constraint: 'must satisfy regular expression '^[a-zA-Z0-9\\-_.]{1,300}$''"
}