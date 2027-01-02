{
  "both": {
    "Code": "ValidationException",
    "Message": "You must specify either the KeySpec or the NumberOfBytes parameter (but not both)."
  },
  "negative_bytes": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value '-1' at 'numberOfBytes' failed to satisfy constraint: Member must have value greater than or equal to 1"
  },
  "neither": {
    "Code": "ValidationException",
    "Message": "You must specify either the KeySpec or the NumberOfBytes parameter (but not both)."
  },
  "too_many_bytes": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value '1025' at 'numberOfBytes' failed to satisfy constraint: Member must have value less than or equal to 1024"
  },
  "unknown_key_spec": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'AES_512' at 'keySpec' failed to satisfy constraint: Member must satisfy enum value set: [AES_256, AES_128]"
  },
  "zero_bytes": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value '0' at 'numberOfBytes' failed to satisfy constraint: Member must have value greater than or equal to 1"
  }
}