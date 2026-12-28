{
  "01 add an index": "ok: PAY_PER_REQUEST 0/0, defines gpk S, pk S; gsi on gpk, INCLUDE [a], ACTIVE, 0/0",
  "02 read it": "count 1 of 1 {a=S a1; gpk=S g; pk=S in}",
  "03 add it again": "ValidationException: One or more parameter values were invalid: Duplicate index name: gsi: PAY_PER_REQUEST 0/0, defines gpk S, pk S; gsi on gpk, INCLUDE [a], ACTIVE, 0/0",
  "04 remove it": "ok: PAY_PER_REQUEST 0/0, defines pk S",
  "05 read the removed index": "ValidationException: The table does not have the specified index: gsi",
  "06 remove it again": "ResourceNotFoundException: Requested resource not found: Index gsi for table TABLE: PAY_PER_REQUEST 0/0, defines pk S",
  "07 add it back": "ok: PAY_PER_REQUEST 0/0, defines gpk S, pk S; gsi on gpk, INCLUDE [a], ACTIVE, 0/0",
  "08 provisioned without an index throughput": "ValidationException: One or more parameter values were invalid: Both ReadCapacityUnits and WriteCapacityUnits must be specified for index: gsi: PAY_PER_REQUEST 0/0, defines gpk S, pk S; gsi on gpk, INCLUDE [a], ACTIVE, 0/0",
  "09 provisioned": "ok: PROVISIONED 5/5, defines gpk S, pk S; gsi on gpk, INCLUDE [a], ACTIVE, 5/5",
  "10 a new index throughput": "ok: PROVISIONED 5/5, defines gpk S, pk S; gsi on gpk, INCLUDE [a], ACTIVE, 2/3",
  "11 a new table throughput": "ok: PROVISIONED 2/3, defines gpk S, pk S; gsi on gpk, INCLUDE [a], ACTIVE, 2/3",
  "11 the same index throughput": "ValidationException: The provisioned throughput for the index gsi will not change. The requested value equals the current value. Current ReadCapacityUnits provisioned for index gsi: 2. Requested ReadCapacityUnits: 2. Current WriteCapacityUnits provisioned for index gsi: 3. Requested WriteCapacityUnits: 3. Refer to the Amazon DynamoDB Developer Guide for current limits and how to request higher limits.: PROVISIONED 2/3, defines gpk S, pk S; gsi on gpk, INCLUDE [a], ACTIVE, 2/3",
  "11 the same table throughput": "ValidationException: The provisioned throughput for the table will not change. The requested value equals the current value. Current ReadCapacityUnits provisioned for the table: 2. Requested ReadCapacityUnits: 2. Current WriteCapacityUnits provisioned for the table: 3. Requested WriteCapacityUnits: 3. Refer to the Amazon DynamoDB Developer Guide for current limits and how to request higher limits.: PROVISIONED 2/3, defines gpk S, pk S; gsi on gpk, INCLUDE [a], ACTIVE, 2/3",
  "12 on demand with a throughput": "ValidationException: One or more parameter values were invalid: Neither ReadCapacityUnits nor WriteCapacityUnits can be specified when BillingMode is PAY_PER_REQUEST: PROVISIONED 2/3, defines gpk S, pk S; gsi on gpk, INCLUDE [a], ACTIVE, 2/3",
  "13 on demand": "ok: PAY_PER_REQUEST 0/0, defines gpk S, pk S; gsi on gpk, INCLUDE [a], ACTIVE, 0/0",
  "14 read it after the changes": "count 1 of 1 {a=S a1; gpk=S g; pk=S in}"
}