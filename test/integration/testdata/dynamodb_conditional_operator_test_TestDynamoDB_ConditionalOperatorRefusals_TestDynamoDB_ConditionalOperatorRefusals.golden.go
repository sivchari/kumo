{
  "PutItem without Expected": "ValidationException: 1 validation error detected: ConditionalOperator cannot be used without Filter or Expected",
  "Query with KeyConditions and no QueryFilter": "ValidationException: ConditionalOperator cannot be used without Filter or Expected",
  "Scan unknown with one condition": "ValidationException: ConditionalOperator can only be used when Filter or Expected has two or more elements",
  "Scan unknown with two conditions": "ValidationException: Value 'XOR' at 'conditionalOperator' failed to satisfy constraint: Member must satisfy enum value set: [AND, OR]",
  "Scan unknown without a filter": "ValidationException: ConditionalOperator cannot be used without Filter or Expected",
  "Scan with AttributesToGet and no filter": "ValidationException: ConditionalOperator cannot be used without Filter or Expected",
  "Scan with an empty filter": "ValidationException: ConditionalOperator cannot be used without Filter or Expected",
  "Scan without a filter": "ValidationException: ConditionalOperator cannot be used without Filter or Expected"
}