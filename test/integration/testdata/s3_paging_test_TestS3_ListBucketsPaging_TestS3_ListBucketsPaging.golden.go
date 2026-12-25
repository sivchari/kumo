{
  "exactPage": [
    "prefix=test-paging-buckets- buckets=test-paging-buckets-a,test-paging-buckets-b,test-paging-buckets-c more=false"
  ],
  "noLimit": [
    "prefix=test-paging-buckets- buckets=test-paging-buckets-a,test-paging-buckets-b,test-paging-buckets-c more=false"
  ],
  "oneMoreThanPage": [
    "prefix=test-paging-buckets- buckets=test-paging-buckets-a,test-paging-buckets-b more=true",
    "prefix=test-paging-buckets- buckets=test-paging-buckets-c more=false"
  ],
  "pagesOfOne": [
    "prefix=test-paging-buckets- buckets=test-paging-buckets-a more=true",
    "prefix=test-paging-buckets- buckets=test-paging-buckets-b more=true",
    "prefix=test-paging-buckets- buckets=test-paging-buckets-c more=false"
  ]
}