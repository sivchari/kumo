{
  "1 put": [
    "ok",
    "ok",
    "ok"
  ],
  "10 delete one of two tags": [
    "second:stable"
  ],
  "11 list": [
    "second:v2",
    "first:v1"
  ],
  "12 delete the last tag": [
    "first:v1"
  ],
  "13 list": [
    "second:v2"
  ],
  "14 delete by digest": [
    "ok",
    "second:latest",
    "second:v2"
  ],
  "15 list": [],
  "16 delete an unknown tag": [
    ":v1 ImageNotFound"
  ],
  "2 put again": [
    "ImageAlreadyExistsException",
    "ImageAlreadyExistsException"
  ],
  "3 list": [
    "second:v2",
    "first:stable",
    "first:v1"
  ],
  "4 list one by one": [
    "second:v2",
    "first:stable",
    "first:v1"
  ],
  "5 move stable": [
    "ok"
  ],
  "6 list": [
    "second:stable",
    "second:v2",
    "first:v1"
  ],
  "7 get by tag": [
    "second:stable"
  ],
  "8 get by digest": [
    "second:"
  ],
  "9 get by digest and the tag of another image": [
    "first:stable ImageTagDoesNotMatchDigest"
  ]
}