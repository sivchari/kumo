{
  "1 immutable": {
    "Answered": [
      "IMMUTABLE"
    ],
    "Described": [
      "IMMUTABLE"
    ],
    "Moves": {
      "dev-1": "ImageTagAlreadyExistsException",
      "v1": "ImageTagAlreadyExistsException"
    }
  },
  "2 immutable except dev-*": {
    "Answered": [
      "IMMUTABLE_WITH_EXCLUSION",
      "WILDCARD dev-*"
    ],
    "Described": [
      "IMMUTABLE_WITH_EXCLUSION",
      "WILDCARD dev-*"
    ],
    "Moves": {
      "dev-1": "ok",
      "v1": "ImageTagAlreadyExistsException"
    }
  },
  "3 mutable": {
    "Answered": [
      "MUTABLE"
    ],
    "Described": [
      "MUTABLE"
    ],
    "Moves": {
      "dev-1": "ok",
      "v1": "ok"
    }
  }
}