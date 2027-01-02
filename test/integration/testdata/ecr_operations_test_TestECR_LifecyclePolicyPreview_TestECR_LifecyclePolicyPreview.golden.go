{
  "all": {
    "more": false,
    "results": "older: 2 EXPIRE  STANDARD; oldest:dev-1 1 TRANSITION ARCHIVE STANDARD",
    "status": "COMPLETE",
    "summary": "expiring 1, transitioning [ARCHIVE 1]"
  },
  "by tag": {
    "more": false,
    "results": "oldest:dev-1 1 TRANSITION ARCHIVE STANDARD",
    "status": "COMPLETE",
    "summary": "expiring 1, transitioning [ARCHIVE 1]"
  },
  "by tag with a page size": "InvalidParameterException 400",
  "first page": {
    "more": true,
    "results": "older: 2 EXPIRE  STANDARD",
    "status": "COMPLETE",
    "summary": "expiring 1, transitioning [ARCHIVE 1]"
  },
  "get before start": "LifecyclePolicyPreviewNotFoundException 400",
  "images after": 4,
  "page of 0": "InvalidParameterException 400",
  "push newer": "ok",
  "push newest": "ok",
  "push older": "ok",
  "push oldest": "ok",
  "second page": {
    "more": false,
    "results": "oldest:dev-1 1 TRANSITION ARCHIVE STANDARD",
    "status": "COMPLETE",
    "summary": "expiring 1, transitioning [ARCHIVE 1]"
  },
  "start": [
    "IN_PROGRESS",
    true
  ],
  "start with the stored policy": "ok",
  "start without any policy": "LifecyclePolicyNotFoundException 400",
  "stored policy previewed": true,
  "untagged": {
    "more": false,
    "results": "older: 2 EXPIRE  STANDARD",
    "status": "COMPLETE",
    "summary": "expiring 1, transitioning [ARCHIVE 1]"
  }
}