{
  "immutable except": {
    "Created": [
      "IMMUTABLE_WITH_EXCLUSION",
      "WILDCARD dev-*",
      "WILDCARD latest"
    ],
    "Described": [
      "IMMUTABLE_WITH_EXCLUSION",
      "WILDCARD dev-*",
      "WILDCARD latest"
    ],
    "Moves": {
      "dev-1": "ok",
      "latest": "ok",
      "latest-1": "ImageTagAlreadyExistsException",
      "my-dev-1": "ImageTagAlreadyExistsException",
      "v1": "ImageTagAlreadyExistsException"
    }
  },
  "mutable except": {
    "Created": [
      "MUTABLE_WITH_EXCLUSION",
      "WILDCARD release*",
      "WILDCARD v*-final"
    ],
    "Described": [
      "MUTABLE_WITH_EXCLUSION",
      "WILDCARD release*",
      "WILDCARD v*-final"
    ],
    "Moves": {
      "latest": "ok",
      "release": "ImageTagAlreadyExistsException",
      "release-1": "ImageTagAlreadyExistsException",
      "v1-final": "ImageTagAlreadyExistsException",
      "v1-rc": "ok"
    }
  }
}