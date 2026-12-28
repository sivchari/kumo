# Changelog

## [v0.35.1](https://github.com/sivchari/kumo/compare/v0.35.0...v0.35.1) - 2026-12-28
- fix(rds): return AWS wire error codes and finish DB subnet group integration by @sivchari in https://github.com/sivchari/kumo/pull/1095
- feat(rds): add DB parameter groups by @sivchari in https://github.com/sivchari/kumo/pull/1098
- feat(iam): add groups, group policies and policy versions by @sivchari in https://github.com/sivchari/kumo/pull/1101
- feat(kms): add key rotation toggles, data key helpers and re-encrypt by @sivchari in https://github.com/sivchari/kumo/pull/1099
- feat(sns): add ConfirmSubscription and PublishBatch by @sivchari in https://github.com/sivchari/kumo/pull/1100
- feat(ec2): add DescribeImages and DescribeSecurityGroupRules by @sivchari in https://github.com/sivchari/kumo/pull/1102
- fix(documentdb): return AWS wire error codes by @sivchari in https://github.com/sivchari/kumo/pull/1103
- fix(rds): return MissingParameter for missing required parameters by @sivchari in https://github.com/sivchari/kumo/pull/1104
- fix(iam): URL-encode policy documents in responses by @sivchari in https://github.com/sivchari/kumo/pull/1105
- fix(kms): return AWS ciphertext errors from Decrypt by @sivchari in https://github.com/sivchari/kumo/pull/1106
- fix(sns): publish follow-ups for numeric strings, FIFO sequence numbers, validation and a data race by @sivchari in https://github.com/sivchari/kumo/pull/1107
- fix(ec2): fix security group revoke, default egress, data race and missing parameter errors by @sivchari in https://github.com/sivchari/kumo/pull/1108
- feat(s3control): tag S3 buckets through ListTagsForResource, TagResource and UntagResource by @sivchari in https://github.com/sivchari/kumo/pull/1116
- fix(kms): return MultiRegionConfiguration for multi-Region keys by @sivchari in https://github.com/sivchari/kumo/pull/1117
- fix(ec2): scope security group names to their VPC by @sivchari in https://github.com/sivchari/kumo/pull/1118
- test(terraform): resolve the provider account ID through STS by @sivchari in https://github.com/sivchari/kumo/pull/1114
- fix: use a single default account ID across services by @sivchari in https://github.com/sivchari/kumo/pull/1119
- fix: resolve self-call base URL from the actual listen address by @sivchari in https://github.com/sivchari/kumo/pull/1120
- fix(kms): reject UpdateAlias across different key types or usages by @sivchari in https://github.com/sivchari/kumo/pull/1121
- fix(kms): enforce EncryptionContext on Decrypt and ReEncrypt by @sivchari in https://github.com/sivchari/kumo/pull/1122
- feat(sns): deliver subscription confirmations to http/https endpoints by @sivchari in https://github.com/sivchari/kumo/pull/1123
- fix(sns): serve the UnsubscribeURL and report real subscription counts by @sivchari in https://github.com/sivchari/kumo/pull/1124
- feat(dynamodb): add backup, restore, endpoint discovery and replica auto scaling operations by @sivchari in https://github.com/sivchari/kumo/pull/1125
- feat(kms): add CreateGrant, ListGrants, ListRetirableGrants, RetireGrant and RevokeGrant by @sivchari in https://github.com/sivchari/kumo/pull/1126
- feat(iam): add user policies, tags, login profiles and UpdateUser by @sivchari in https://github.com/sivchari/kumo/pull/1127
- fix(sqs): match AWS queue attribute defaults, reporting and validation by @sivchari in https://github.com/sivchari/kumo/pull/1129
- fix(sqs): match AWS CreateQueue, FIFO deduplication, redrive document and message size behavior by @sivchari in https://github.com/sivchari/kumo/pull/1130
- feat(ec2): add Elastic IP, EBS volume and snapshot, network interface and key pair import operations by @sivchari in https://github.com/sivchari/kumo/pull/1128
- ci: upload the kumo server log when integration tests fail by @sivchari in https://github.com/sivchari/kumo/pull/1131
- fix(iam): enforce inline policy size quota on roles and groups by @sivchari in https://github.com/sivchari/kumo/pull/1132
- fix(sqs): keep FIFO deduplication IDs after delete and enforce RedriveAllowPolicy by @sivchari in https://github.com/sivchari/kumo/pull/1133
- feat(ec2): support aws_instance with DescribeInstanceTypes and DescribeInstanceAttribute by @sivchari in https://github.com/sivchari/kumo/pull/1134
- feat(kms): support imported key material by @sivchari in https://github.com/sivchari/kumo/pull/1135
- feat(dynamodb): export tables to S3 and import tables from S3 by @sivchari in https://github.com/sivchari/kumo/pull/1136
- ci: raise the terraform e2e go test timeout to 30m by @sivchari in https://github.com/sivchari/kumo/pull/1137
- feat(eventbridge): deliver rule targets to Step Functions and SNS by @sivchari in https://github.com/sivchari/kumo/pull/1138
- feat(secretsmanager): add rotation, tagging and version operations by @sivchari in https://github.com/sivchari/kumo/pull/1139
- feat(kms): rotate key material on demand, including imported material by @sivchari in https://github.com/sivchari/kumo/pull/1141
- feat(sns): add mobile push and SMS opt-out operations by @sivchari in https://github.com/sivchari/kumo/pull/1140
- fix(sns): require PlatformPrincipal for MPNS platform applications by @sivchari in https://github.com/sivchari/kumo/pull/1143
- test(integration): log SDK retries in integration test clients by @sivchari in https://github.com/sivchari/kumo/pull/1144
- fix(dynamodb): apply documented table deletion and import/export limits by @sivchari in https://github.com/sivchari/kumo/pull/1146
- fix(secretsmanager): follow up on idempotency, policies, scheduled rotation and versions by @sivchari in https://github.com/sivchari/kumo/pull/1147
- fix(eventbridge): complete the event envelope and fix default-bus rule ARNs by @sivchari in https://github.com/sivchari/kumo/pull/1148
- fix(ec2): respect the instance state in start, stop and terminate by @sivchari in https://github.com/sivchari/kumo/pull/1151
- fix(eventbridge): honor SqsParameters, DeadLetterConfig and RetryPolicy on targets by @sivchari in https://github.com/sivchari/kumo/pull/1152
- feat(acmpca): add AWS Private CA by @sivchari in https://github.com/sivchari/kumo/pull/1149
- fix(eventbridge): match rules on the whole event envelope by @sivchari in https://github.com/sivchari/kumo/pull/1155
- fix(eventbridge): do not send events to schedule-only rules by @sivchari in https://github.com/sivchari/kumo/pull/1156
- feat(budgets): add the AWS Budgets service by @sivchari in https://github.com/sivchari/kumo/pull/1158
- fix(ec2): match AWS on stop, terminate, launch and instance errors by @sivchari in https://github.com/sivchari/kumo/pull/1154
- fix(ec2): fix stale Describe results after a restart and related AWS differences by @sivchari in https://github.com/sivchari/kumo/pull/1161
- test(sqs): cover delayed send reaching every parked long poller by @sivchari in https://github.com/sivchari/kumo/pull/1160
- fix(eventbridge): follow up on pattern matching and request limits by @sivchari in https://github.com/sivchari/kumo/pull/1159
- fix(sqs): match SQS delivery ordering, delays and long poll behaviour by @sivchari in https://github.com/sivchari/kumo/pull/1162
- feat(autoscaling): add Amazon EC2 Auto Scaling by @sivchari in https://github.com/sivchari/kumo/pull/1163
- fix: refuse out-of-range times and route multi-word SDK service names by @sivchari in https://github.com/sivchari/kumo/pull/1166
- fix(ec2): apply filters and pagination in DescribeInstances by @sivchari in https://github.com/sivchari/kumo/pull/1164
- fix(server): route CloudWatch and rds-signed Query requests without an api/ name by @sivchari in https://github.com/sivchari/kumo/pull/1171
- feat(ec2): add launch templates by @sivchari in https://github.com/sivchari/kumo/pull/1165
- fix(server): route rds-signed requests from the AWS CLI and boto3 by @sivchari in https://github.com/sivchari/kumo/pull/1173
- fix(ec2): apply the filters of the Describe operations by @sivchari in https://github.com/sivchari/kumo/pull/1172
- fix(sfn): keep a panicking execution from ending the server by @sivchari in https://github.com/sivchari/kumo/pull/1177
- feat(autoscaling): let groups use launch templates by @sivchari in https://github.com/sivchari/kumo/pull/1174
- fix: refuse negative page sizes instead of panicking by @sivchari in https://github.com/sivchari/kumo/pull/1176
- test(dynamodb): stop depending on the gzip size in the CLI import golden by @sivchari in https://github.com/sivchari/kumo/pull/1178
- feat(neptune,documentdb): modify and tag clusters and instances under rds ARNs by @sivchari in https://github.com/sivchari/kumo/pull/1179
- feat(ec2): let Terraform destroy and update route tables by @sivchari in https://github.com/sivchari/kumo/pull/1186
- fix(dynamodb): query by a binary partition key by @dchaudhari7177 in https://github.com/sivchari/kumo/pull/1185
- fix(dynamodb): accept newlines in condition expressions by @dchaudhari7177 in https://github.com/sivchari/kumo/pull/1184
- fix(rds,documentdb,neptune): refuse to delete protected or non-empty DB clusters by @sivchari in https://github.com/sivchari/kumo/pull/1187
- feat(ec2): give every VPC a default security group by @sivchari in https://github.com/sivchari/kumo/pull/1189
- fix(dynamodb): store and compare item keys as DynamoDB does by @sivchari in https://github.com/sivchari/kumo/pull/1188
- feat(autoscaling): replace instances with an instance refresh by @sivchari in https://github.com/sivchari/kumo/pull/1180
- fix: recover panics of background goroutines by @sivchari in https://github.com/sivchari/kumo/pull/1181
- fix: keep paged lists stable across pages by @sivchari in https://github.com/sivchari/kumo/pull/1182
- fix(appmesh,forecast,organizations): load the timestamps saved in snapshots by @sivchari in https://github.com/sivchari/kumo/pull/1195
- fix(dynamodb): refuse out-of-range arithmetic and keep an unloadable snapshot by @sivchari in https://github.com/sivchari/kumo/pull/1196
- feat(ec2): add network ACLs by @sivchari in https://github.com/sivchari/kumo/pull/1193
- fix(storage): keep a snapshot that did not load instead of overwriting it by @sivchari in https://github.com/sivchari/kumo/pull/1199
- fix(sns): stop repeating HTTP deliveries when idle connections are closed by @sivchari in https://github.com/sivchari/kumo/pull/1202
- fix(dynamodb): refuse requests that address one item twice by @sivchari in https://github.com/sivchari/kumo/pull/1198
- feat(rds): add Aurora cluster membership by @sivchari in https://github.com/sivchari/kumo/pull/1191
- feat(autoscaling): fail, roll back and skip matching in an instance refresh by @sivchari in https://github.com/sivchari/kumo/pull/1197
- fix(ec2): compare security group names in a VPC without case by @sivchari in https://github.com/sivchari/kumo/pull/1194
- test: close persisting storages before their temp dirs are removed by @sivchari in https://github.com/sivchari/kumo/pull/1200
- fix: keep outbound HTTP clients off the shared connection pool by @sivchari in https://github.com/sivchari/kumo/pull/1203
- fix(rds): require a final snapshot or SkipFinalSnapshot on delete by @sivchari in https://github.com/sivchari/kumo/pull/1205
- fix(cli): name flags and commands as the AWS CLI does by @sivchari in https://github.com/sivchari/kumo/pull/1201
- fix(storage): start empty when a snapshot does not load by @sivchari in https://github.com/sivchari/kumo/pull/1208
- fix(ec2): refuse to delete security groups and subnets in use by @sivchari in https://github.com/sivchari/kumo/pull/1206
- test: give integration test names a random suffix by @sivchari in https://github.com/sivchari/kumo/pull/1218
- docs: add security policy and safe-use guidance by @MuhammadArsalanSiddique in https://github.com/sivchari/kumo/pull/1157
- fix(dynamodb): resolve attribute names and list elements in conditions by @sivchari in https://github.com/sivchari/kumo/pull/1222
- fix(kinesis): page ListShards and report more results only when some follow by @sivchari in https://github.com/sivchari/kumo/pull/1204
- fix(kms,iam,sqs): page lists that truncated or ignored paging parameters by @sivchari in https://github.com/sivchari/kumo/pull/1207
- fix(cloudwatchlogs): page GetLogEvents and FilterLogEvents by @sivchari in https://github.com/sivchari/kumo/pull/1210
- fix(s3): page ListMultipartUploads, ListObjectVersions, ListParts and ListBuckets by @sivchari in https://github.com/sivchari/kumo/pull/1211
- fix(sfn): return nextToken from the lists and GetExecutionHistory by @sivchari in https://github.com/sivchari/kumo/pull/1213
- fix(cloudfront): persist public keys and key groups by @sivchari in https://github.com/sivchari/kumo/pull/1212
- fix(cloudcontrol): answer ResourceNotFoundException for a missing VPC or subnet by @sivchari in https://github.com/sivchari/kumo/pull/1214
- fix(apigateway): keep the root resource ID across restarts by @sivchari in https://github.com/sivchari/kumo/pull/1221
- test(sfn): wait for the execution before reading its history by @sivchari in https://github.com/sivchari/kumo/pull/1259
- fix(autoscaling): end a cancel and keep the healthy maximum during a refresh by @sivchari in https://github.com/sivchari/kumo/pull/1209
- fix(autoscaling): hold back only what a pending rebalance replaces during a scale in by @sivchari in https://github.com/sivchari/kumo/pull/1215
- fix(neptune,documentdb): require a final snapshot or SkipFinalSnapshot on delete by @sivchari in https://github.com/sivchari/kumo/pull/1219
- fix(eventbridge): page the list operations and report missing buses and rules by @sivchari in https://github.com/sivchari/kumo/pull/1227
- fix(ecr): page DescribeRepositories and check maxResults and tokens by @sivchari in https://github.com/sivchari/kumo/pull/1229
- fix(cognito): page ListUserPools, ListUserPoolClients and ListUsers by @sivchari in https://github.com/sivchari/kumo/pull/1232
- fix(ecr): keep the push date on a re-push and report unknown repositories by @sivchari in https://github.com/sivchari/kumo/pull/1241
- fix(rds): match identifiers in any case and complete manual snapshot calls by @sivchari in https://github.com/sivchari/kumo/pull/1261
- fix(storage): write nothing once a service has saved on Close by @sivchari in https://github.com/sivchari/kumo/pull/1260
- fix(dynamodb): parse expressions fully before evaluating them by @sivchari in https://github.com/sivchari/kumo/pull/1256
- fix(ecr): keep several tags per image and answer client errors with 400 by @sivchari in https://github.com/sivchari/kumo/pull/1262
- fix(ssm): range-check MaxResults and refuse foreign NextTokens by @sivchari in https://github.com/sivchari/kumo/pull/1228
- fix(lambda): release the invoke gate when a sync invocation panics by @sivchari in https://github.com/sivchari/kumo/pull/1223
- fix(lambda): answer conflicts for duplicate event source mappings and permissions by @sivchari in https://github.com/sivchari/kumo/pull/1242
- fix(lambda): return copies from storage so responses do not race with updates by @sivchari in https://github.com/sivchari/kumo/pull/1225
- fix(lambda): end runtime waits on shutdown, clear deleted state and honour Qualifier by @sivchari in https://github.com/sivchari/kumo/pull/1243
- fix(glue): page GetDatabases and GetTables by @sivchari in https://github.com/sivchari/kumo/pull/1249
- fix(server): close the services within docker stop's grace period by @sivchari in https://github.com/sivchari/kumo/pull/1270
- feat(lambda): publish versions and manage aliases by @sivchari in https://github.com/sivchari/kumo/pull/1271
- fix(acm): page ListCertificates by @sivchari in https://github.com/sivchari/kumo/pull/1251
- fix(secretsmanager): count tag lengths in characters, not bytes by @MahmudovMZ in https://github.com/sivchari/kumo/pull/1269
- fix(lambda): validate requests and keep self-managed Kafka mappings by @sivchari in https://github.com/sivchari/kumo/pull/1273
- fix(server): keep services usable in and after a testing/synctest bubble by @sivchari in https://github.com/sivchari/kumo/pull/1275
- feat(secretsmanager): add secret replication by @MahmudovMZ in https://github.com/sivchari/kumo/pull/1268
- test(terraform): keep fixture inits off the provider registry by @sivchari in https://github.com/sivchari/kumo/pull/1276
- fix(server): deliver between services in process so that a stop does not refuse them by @sivchari in https://github.com/sivchari/kumo/pull/1278
- fix(cognito): filter the users that ListUsers returns by @sivchari in https://github.com/sivchari/kumo/pull/1279
- feat(ec2): add gateway and interface VPC endpoints by @sivchari in https://github.com/sivchari/kumo/pull/1235
- fix(ec2): look up security group names ignoring case by @sivchari in https://github.com/sivchari/kumo/pull/1244
- fix(dynamodb): apply legacy parameters, Select and secondary index behaviour by @sivchari in https://github.com/sivchari/kumo/pull/1267
- fix(secretsmanager): apply the documented request limits by @sivchari in https://github.com/sivchari/kumo/pull/1280
- test(terraform): resolve the plugin cache directory and drop the fixtures' init retry by @sivchari in https://github.com/sivchari/kumo/pull/1281
- feat(ssm): apply the documented parameter filters by @sivchari in https://github.com/sivchari/kumo/pull/1282
- feat(sns): dead-letter queues for subscriptions, and CreateTopic conflicts by @sivchari in https://github.com/sivchari/kumo/pull/1283
- fix(lambda): keep invocation IDs and traces, and store mapping and capacity provider settings by @sivchari in https://github.com/sivchari/kumo/pull/1284
- feat(ec2): describe VPC endpoint services by @sivchari in https://github.com/sivchari/kumo/pull/1289
- fix(ci): open issues for govulncheck findings again by @geographybuff in https://github.com/sivchari/kumo/pull/1239
- feat(cognito): update and delete user attributes by @sivchari in https://github.com/sivchari/kumo/pull/1288
- fix(iam): apply the Scope of ListPolicies and check PathPrefix by @sivchari in https://github.com/sivchari/kumo/pull/1285
- fix(s3): group ListMultipartUploads by delimiter by @sivchari in https://github.com/sivchari/kumo/pull/1286
- ci: run the Go 1.27 unit tests with Go 1.27 by @sivchari in https://github.com/sivchari/kumo/pull/1277
- feat(kinesis): apply the ShardFilter of ListShards by @sivchari in https://github.com/sivchari/kumo/pull/1287
- fix(cloudwatchlogs): follow the API reference for log events and describe calls by @sivchari in https://github.com/sivchari/kumo/pull/1290
- fix(dynamodb): refuse requests DynamoDB refuses, with its messages by @sivchari in https://github.com/sivchari/kumo/pull/1291
- fix(secretsmanager): check replicas, rotation settings and policies as AWS does by @sivchari in https://github.com/sivchari/kumo/pull/1292
- fix(eventbridge): treat a full Lambda queue as a throttle instead of a delivery by @sivchari in https://github.com/sivchari/kumo/pull/1293
- feat(ec2): routes, egress-only gateways, VPC CIDR blocks and NAT interfaces by @sivchari in https://github.com/sivchari/kumo/pull/1294
- fix(elbv2): page the Describe lists and report missing resources by @sivchari in https://github.com/sivchari/kumo/pull/1233
- fix(route53): refuse list parameters that name no page by @sivchari in https://github.com/sivchari/kumo/pull/1231
- feat(ecr): add DescribeImages by @sivchari in https://github.com/sivchari/kumo/pull/1266
- fix(ec2): honor DryRun and the CreateNetworkAcl client token by @sivchari in https://github.com/sivchari/kumo/pull/1224
- fix(athena): page ListQueryExecutions and GetQueryResults by @sivchari in https://github.com/sivchari/kumo/pull/1253
- fix(sns): refuse tags of a missing topic and invalid NextTokens by @sivchari in https://github.com/sivchari/kumo/pull/1254
- fix(eks): page ListClusters and ListNodegroups by @sivchari in https://github.com/sivchari/kumo/pull/1255
- fix(firehose): resume listings after removed names and check Limit by @sivchari in https://github.com/sivchari/kumo/pull/1257
- fix(batch): page DescribeComputeEnvironments and DescribeJobQueues by @sivchari in https://github.com/sivchari/kumo/pull/1258
- fix(rds,neptune,docdb): match names in any case and share identifiers by @sivchari in https://github.com/sivchari/kumo/pull/1263
- fix(glue): filter GetTables by Expression and keep tags with their resources by @sivchari in https://github.com/sivchari/kumo/pull/1272
- fix(acm): filter ListCertificates by key type and sort it by @sivchari in https://github.com/sivchari/kumo/pull/1274
- fix: print response times in UTC and list uploads of a key in initiation order by @sivchari in https://github.com/sivchari/kumo/pull/1297
- fix: match CloudWatch Logs filter patterns and read compressed requests by @sivchari in https://github.com/sivchari/kumo/pull/1295
- fix(ecr): refuse what BatchGetImage does not take by @sivchari in https://github.com/sivchari/kumo/pull/1298
- fix(elbv2): return copies from storage, track target group use and refuse unknown target groups by @sivchari in https://github.com/sivchari/kumo/pull/1299
- feat(route53): support private hosted zones and filter ListHostedZones by @sivchari in https://github.com/sivchari/kumo/pull/1300

## [v0.35.0](https://github.com/sivchari/kumo/compare/v0.34.0...v0.35.0) - 2026-12-18
- fix(s3): stop DELETE ?tagging / ?cors and PUT ?acl falling through by @sivchari in https://github.com/sivchari/kumo/pull/1090
- feat(ec2): add DescribeRegions and DescribeAvailabilityZones by @sivchari in https://github.com/sivchari/kumo/pull/1091
- feat(rds): add DB subnet groups and resource tagging by @sivchari in https://github.com/sivchari/kumo/pull/1093
- ci(release): publish container images to Docker Hub via dockers_v2 by @sivchari in https://github.com/sivchari/kumo/pull/1094
- release v0.35.0 by @sivchari in https://github.com/sivchari/kumo/pull/1096

## [v0.34.0](https://github.com/sivchari/kumo/compare/v0.33.1...v0.34.0) - 2026-12-16
- ci: switch read-only checks from pull_request_target to pull_request by @sivchari in https://github.com/sivchari/kumo/pull/1035
- fix(sqs): return QueueUrl on the endpoint that served the request by @sivchari in https://github.com/sivchari/kumo/pull/1037
- fix(cli-gen): group generated imports as standard, third-party, local module by @sivchari in https://github.com/sivchari/kumo/pull/1038
- docs(readme): add measured footprint numbers by @sivchari in https://github.com/sivchari/kumo/pull/1039
- ci: build and smoke test docker/Dockerfile when it or go.mod changes by @wakame1367 in https://github.com/sivchari/kumo/pull/1020
- fix(server): pass the request path as sent to handlers by @wakame1367 in https://github.com/sivchari/kumo/pull/1023
- ci(terraform-e2e): upload the kumo log as an artifact by @wakame1367 in https://github.com/sivchari/kumo/pull/1024
- fix(route53): store hosted zone names in lowercase by @wakame1367 in https://github.com/sivchari/kumo/pull/1026
- fix(route53): generate hosted zone and change IDs within 32 characters by @wakame1367 in https://github.com/sivchari/kumo/pull/1022
- fix(dynamodb): paginate index queries reliably by @frodeaa in https://github.com/sivchari/kumo/pull/1010
- fix(dynamodb): compare lists, maps and sets in conditions by @frodeaa in https://github.com/sivchari/kumo/pull/1011
- fix(cloudfront): derive edge TTLs from the behavior's cache policy by @wakame1367 in https://github.com/sivchari/kumo/pull/1019
- feat(cloudfront): apply custom error responses at the edge by @wakame1367 in https://github.com/sivchari/kumo/pull/1021
- feat(route53): honour ListResourceRecordSets start and paging parameters by @wakame1367 in https://github.com/sivchari/kumo/pull/1025
- ci(docker): rebuild on go.sum changes and extend the smoke stop timeout by @sivchari in https://github.com/sivchari/kumo/pull/1040
- fix(cloudfront): do not carry Set-Cookie onto custom error pages by @sivchari in https://github.com/sivchari/kumo/pull/1041
- test(server): pin ServeMux path assumptions and encoded S3 key routing by @sivchari in https://github.com/sivchari/kumo/pull/1042
- test(route53): assert generated hosted zone and change IDs by @sivchari in https://github.com/sivchari/kumo/pull/1045
- fix(dynamodb): validate start keys and bound number range by @sivchari in https://github.com/sivchari/kumo/pull/1044
- fix(route53): apply a change batch atomically by @wakame1367 in https://github.com/sivchari/kumo/pull/1050
- fix(route53): store record names fully qualified by @wakame1367 in https://github.com/sivchari/kumo/pull/1017
- feat(acm): support certificate tags by @wakame1367 in https://github.com/sivchari/kumo/pull/1018
- fix(dynamodb): honor ReturnValuesOnConditionCheckFailure by @0z5a in https://github.com/sivchari/kumo/pull/1052
- fix(dynamodb): always include UnprocessedItems in BatchWriteItem by @jayhemnani9910 in https://github.com/sivchari/kumo/pull/1048
- fix(dynamodb): project nested document paths by @jayhemnani9910 in https://github.com/sivchari/kumo/pull/1051
- fix(route53): avoid allocations in findRecordIndex and assert duplicate CREATE error code by @sivchari in https://github.com/sivchari/kumo/pull/1053
- fix(dynamodb): validate ProjectionExpression paths and ReturnValuesOnConditionCheckFailure by @sivchari in https://github.com/sivchari/kumo/pull/1054
- fix(dynamodb): split update expression clauses on any whitespace by @paoValle in https://github.com/sivchari/kumo/pull/1047
- feat(acm): issue DNS-validated certificates by @wakame1367 in https://github.com/sivchari/kumo/pull/1049
- fix(dynamodb): scan update clauses before resolving names and validate syntax by @sivchari in https://github.com/sivchari/kumo/pull/1055
- fix(acm): generate keys for every KeyAlgorithm of stored certificates by @sivchari in https://github.com/sivchari/kumo/pull/1056
- fix(dynamodb): keep numbers exact in SET arithmetic and ADD by @jayhemnani9910 in https://github.com/sivchari/kumo/pull/1064
- fix(s3): page common prefixes together with keys by @jayhemnani9910 in https://github.com/sivchari/kumo/pull/1068
- fix(route53): do not skip a zone between ListHostedZones pages by @Adham-Kiwan in https://github.com/sivchari/kumo/pull/1065
- fix(route53): order ListHostedZonesByName by reversed labels by @Adham-Kiwan in https://github.com/sivchari/kumo/pull/1066
- fix(dynamodb): report None for items that did not fail by @Adham-Kiwan in https://github.com/sivchari/kumo/pull/1067
- chore(deps): bump golang.org/x/crypto from 0.47.0 to 0.52.0 by @dependabot[bot] in https://github.com/sivchari/kumo/pull/1057
- chore(deps): bump github.com/aws/aws-sdk-go-v2/service/lambda from 1.88.0 to 1.88.5 in /test by @dependabot[bot] in https://github.com/sivchari/kumo/pull/1059
- chore(deps): bump github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream from 1.7.4 to 1.7.8 in /test by @dependabot[bot] in https://github.com/sivchari/kumo/pull/1060
- chore(deps): bump github.com/aws/aws-sdk-go-v2/service/kinesis from 1.43.0 to 1.43.5 in /test by @dependabot[bot] in https://github.com/sivchari/kumo/pull/1062
- fix(dynamodb): apply list_append in SET update expressions by @jayhemnani9910 in https://github.com/sivchari/kumo/pull/1063
- chore(deps): bump github.com/aws/aws-sdk-go-v2/service/s3 from 1.96.0 to 1.97.3 in /test by @dependabot[bot] in https://github.com/sivchari/kumo/pull/1061
- chore(deps): bump github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs from 1.63.1 to 1.65.0 in /test by @dependabot[bot] in https://github.com/sivchari/kumo/pull/1058
- fix(dynamodb): reject invalid list_append operands and tidy follow-ups by @sivchari in https://github.com/sivchari/kumo/pull/1069
- test(terraform): retry steps hit by the smithy-go closed-connection race by @sivchari in https://github.com/sivchari/kumo/pull/1070
- fix(sqs): return MD5OfMessageAttributes for messages with attributes by @jayhemnani9910 in https://github.com/sivchari/kumo/pull/1071
- fix(s3): leave deleted keys out of ListObjects in versioned buckets by @jayhemnani9910 in https://github.com/sivchari/kumo/pull/1072
- fix(sqs): keep in-flight messages across restarts by @jayhemnani9910 in https://github.com/sivchari/kumo/pull/1074
- fix(cloudfront): cache error responses by minimum TTL by @Ha1baraA11 in https://github.com/sivchari/kumo/pull/1073
- fix: follow-ups for CloudFront error caching and SQS attribute MD5 by @sivchari in https://github.com/sivchari/kumo/pull/1075
- feat(sqs): support MessageSystemAttributes (AWSTraceHeader) on send by @sivchari in https://github.com/sivchari/kumo/pull/1076
- fix(sqs): return only the attributes ReceiveMessage was asked for by @sivchari in https://github.com/sivchari/kumo/pull/1077
- fix(sqs): populate AWS system attributes on received messages by @sivchari in https://github.com/sivchari/kumo/pull/1078
- fix(dynamodb): support nested document paths and missing-attribute errors in UpdateExpression by @sivchari in https://github.com/sivchari/kumo/pull/1079
- fix(sqs): wake long polls when a message becomes visible by @sivchari in https://github.com/sivchari/kumo/pull/1081
- feat(cloudwatch): accept AWS JSON 1.0 requests by @frodeaa in https://github.com/sivchari/kumo/pull/1012
- fix(query): answer EC2 in its error shape and keep non-canonical numbers as text by @frodeaa in https://github.com/sivchari/kumo/pull/1080
- fix(helm): inject AWS env with a Kyverno MutatingPolicy by @sivchari in https://github.com/sivchari/kumo/pull/1083
- release v0.34.0 by @sivchari in https://github.com/sivchari/kumo/pull/1082

## [v0.33.1](https://github.com/sivchari/kumo/compare/v0.33.0...v0.33.1) - 2026-10-23
- fix(docker): build with Go 1.26.8 to match go.mod toolchain by @sivchari in https://github.com/sivchari/kumo/pull/1030
- release v0.33.1 by @sivchari in https://github.com/sivchari/kumo/pull/1032

## [v0.33.0](https://github.com/sivchari/kumo/compare/v0.32.0...v0.33.0) - 2026-10-23
- test: eliminate flaky timing in integration tests and add synctest coverage by @sivchari in https://github.com/sivchari/kumo/pull/981
- feat(server): route signed requests by SigV4 credential scope by @sivchari in https://github.com/sivchari/kumo/pull/977
- feat(sesv2): serve AWS-faithful paths via SigV4 scope routing by @sivchari in https://github.com/sivchari/kumo/pull/978
- feat(lambda): route by SigV4 credential scope by @sivchari in https://github.com/sivchari/kumo/pull/979
- feat(iam): route by SigV4 credential scope by @sivchari in https://github.com/sivchari/kumo/pull/980
- feat(eks): route by SigV4 credential scope by @sivchari in https://github.com/sivchari/kumo/pull/982
- feat(appsync): route by SigV4 credential scope by @sivchari in https://github.com/sivchari/kumo/pull/985
- feat(kafka): route by SigV4 credential scope by @sivchari in https://github.com/sivchari/kumo/pull/986
- feat(scheduler): route by SigV4 credential scope by @sivchari in https://github.com/sivchari/kumo/pull/987
- feat(dlm): route by SigV4 credential scope by @sivchari in https://github.com/sivchari/kumo/pull/988
- feat(apigateway): route by SigV4 credential scope by @sivchari in https://github.com/sivchari/kumo/pull/983
- feat(apigatewayv2): route by SigV4 credential scope by @sivchari in https://github.com/sivchari/kumo/pull/984
- chore(server): drop dead route prefixes for scope-routed services by @sivchari in https://github.com/sivchari/kumo/pull/996
- test(terraform): support multi-step lifecycle fixtures and fail on destroy errors by @wakame1367 in https://github.com/sivchari/kumo/pull/992
- fix(cloudfront): round-trip distribution logging config by @wakame1367 in https://github.com/sivchari/kumo/pull/993
- feat(cloudfront): add cache policy API by @wakame1367 in https://github.com/sivchari/kumo/pull/994
- fix(s3): persist and serve bucket tags by @shiaho777 in https://github.com/sivchari/kumo/pull/973
- fix(sqs): honor the queue ReceiveMessageWaitTimeSeconds by @shiaho777 in https://github.com/sivchari/kumo/pull/975
- fix(sqs): report delayed messages separately in GetQueueAttributes by @shiaho777 in https://github.com/sivchari/kumo/pull/974
- test(sqs): pass WaitTimeSeconds as a pointer in the synctest helpers by @sivchari in https://github.com/sivchari/kumo/pull/997
- fix(sqs): validate wait time ranges and cover the delayed transition by @sivchari in https://github.com/sivchari/kumo/pull/998
- fix(s3): reject duplicate tag keys in PutBucketTagging by @sivchari in https://github.com/sivchari/kumo/pull/999
- fix(s3): reject duplicate tag keys in object tagging and tag-on-create by @sivchari in https://github.com/sivchari/kumo/pull/1000
- refactor: replace local pointer helpers with new(expr) by @sivchari in https://github.com/sivchari/kumo/pull/1001
- feat(cloudfront): add response headers policy API by @wakame1367 in https://github.com/sivchari/kumo/pull/995
- fix(cloudfront): validate policy references on distribution create and update by @sivchari in https://github.com/sivchari/kumo/pull/1002
- feat(logs): persist log group tags by @mizchi in https://github.com/sivchari/kumo/pull/826
- feat(elbv2): persist tags for Terraform refresh by @mizchi in https://github.com/sivchari/kumo/pull/829
- fix(cloudfront): return 409 for DistributionAlreadyExists and de-collide e2e caller references by @sivchari in https://github.com/sivchari/kumo/pull/1003
- feat: S3 object lock, CloudTrail ARN/tagging and Firehose tagging read-back fixes by @sivchari in https://github.com/sivchari/kumo/pull/1006
- feat(verifiedpermissions): add Amazon Verified Permissions with Cedar policy evaluation by @sivchari in https://github.com/sivchari/kumo/pull/1005
- feat(cognito): issue signed JWTs, publish JWKS, and add three admin APIs by @sivchari in https://github.com/sivchari/kumo/pull/1004
- feat(apigateway): invoke REQUEST-type Lambda authorizers in execute-api by @sivchari in https://github.com/sivchari/kumo/pull/1007
- fix(s3): generate random identifiers with crypto/rand by @sivchari in https://github.com/sivchari/kumo/pull/1013
- refactor: use sync.WaitGroup.Go for goroutine fan-out by @sivchari in https://github.com/sivchari/kumo/pull/1014
- fix(sqs): wake every long poller on new messages by @sivchari in https://github.com/sivchari/kumo/pull/1015
- fix(sfn): wait for nested execution via completion channel and make stop final by @sivchari in https://github.com/sivchari/kumo/pull/1016
- fix(s3): return user metadata headers in lower case by @frodeaa in https://github.com/sivchari/kumo/pull/1009
- feat(sesv2): render stored templates for single and bulk email by @sakajunquality in https://github.com/sivchari/kumo/pull/1028
- release v0.33.0 by @sivchari in https://github.com/sivchari/kumo/pull/1029

## [v0.32.0](https://github.com/sivchari/kumo/compare/v0.31.0...v0.32.0) - 2026-10-05
- feat(httptest): Support Go 1.27 httptest.NewTestServer by @thomasf in https://github.com/sivchari/kumo/pull/953
- feat(dynamodb): add DescribeLimits support by @alecoletti in https://github.com/sivchari/kumo/pull/960
- feat(cloudfront): serve kumo-hosted custom origins in-process by @wakame1367 in https://github.com/sivchari/kumo/pull/955
- test(dynamodb): verify DescribeLimits with golden files by @sivchari in https://github.com/sivchari/kumo/pull/966
- feat(cloudfront): support CreateDistributionWithTags and resource tagging by @sivchari in https://github.com/sivchari/kumo/pull/968
- refactor(cloudfront): extract path pattern matching and validate path patterns by @sivchari in https://github.com/sivchari/kumo/pull/965
- fix(cloudfront): improve OAC signing fidelity and error surfacing by @sivchari in https://github.com/sivchari/kumo/pull/967
- fix(cloudfront): always emit AWS-mandatory empty elements in distribution XML by @sivchari in https://github.com/sivchari/kumo/pull/970
- fix(cloudfront): report distributions as Deployed and invalidations as Completed by @sivchari in https://github.com/sivchari/kumo/pull/971
- test(cloudfront): add Terraform fixture for ordered cache behaviors by @sivchari in https://github.com/sivchari/kumo/pull/969
- release v0.32.0 by @sivchari in https://github.com/sivchari/kumo/pull/972

## [v0.31.0](https://github.com/sivchari/kumo/compare/v0.30.0...v0.31.0) - 2026-09-29
- fix(s3): enforce POST policy conditions by @wakame1367 in https://github.com/sivchari/kumo/pull/936
- feat(sns): deliver notifications to Lambda subscriptions by @wakame1367 in https://github.com/sivchari/kumo/pull/938
- fix(lambda): derive the Runtime API deadline from the function's Timeout by @MH4GF in https://github.com/sivchari/kumo/pull/947
- feat(lambda): add function URL configuration APIs by @wakame1367 in https://github.com/sivchari/kumo/pull/942
- fix(sns): honor MessageStructure=json in Publish by @wakame1367 in https://github.com/sivchari/kumo/pull/940
- feat(lambda): add function URL invocation by @wakame1367 in https://github.com/sivchari/kumo/pull/943
- fix(lambda): resolve FunctionName given as a full or partial ARN by @MH4GF in https://github.com/sivchari/kumo/pull/948
- fix(sns): put the subscription ARN in the envelope UnsubscribeURL by @sivchari in https://github.com/sivchari/kumo/pull/951
- release v0.31.0 by @sivchari in https://github.com/sivchari/kumo/pull/952

## [v0.30.0](https://github.com/sivchari/kumo/compare/v0.29.0...v0.30.0) - 2026-09-15
- fix(ci): run fuzz tests with go1.27.1 to avoid spurious deadline failures by @sivchari in https://github.com/sivchari/kumo/pull/928
- feat(s3): support SNS TopicConfiguration in bucket notifications by @sivchari in https://github.com/sivchari/kumo/pull/929
- feat(test): terraform e2e AWS provider version override and v6 matrix by @sivchari in https://github.com/sivchari/kumo/pull/930
- fix(s3): reject overlapping notification filter rules by @sivchari in https://github.com/sivchari/kumo/pull/931
- chore(lint): resolve findings surfaced by golangci-lint v2.13 by @sivchari in https://github.com/sivchari/kumo/pull/932
- chore: bump Go toolchain to go1.26.8 and golangci-lint to v2.13.2 by @sivchari in https://github.com/sivchari/kumo/pull/933

## [v0.29.0](https://github.com/sivchari/kumo/compare/v0.28.1...v0.29.0) - 2026-09-04
- feat(sqs): add AddPermission and RemovePermission by @sivchari in https://github.com/sivchari/kumo/pull/915
- feat(s3): support If-Match / If-None-Match conditional writes on PutObject by @shiv3 in https://github.com/sivchari/kumo/pull/918
- release v0.29.0 by @sivchari in https://github.com/sivchari/kumo/pull/919
- fix(lambda): return Tags and LastUpdateStatus so terraform can manage functions by @wakame1367 in https://github.com/sivchari/kumo/pull/921
- fix(s3): round-trip and apply notification key filters (prefix/suffix) by @wakame1367 in https://github.com/sivchari/kumo/pull/922
- fix(s3): stream persistent object uploads to disk by @shiv3 in https://github.com/sivchari/kumo/pull/926

## [v0.28.1](https://github.com/sivchari/kumo/compare/v0.28.0...v0.28.1) - 2026-08-07
- fix(ci): reduce fuzz test worker parallelism to avoid CI flake by @sivchari in https://github.com/sivchari/kumo/pull/912
- fix(cli): restore v0.27.0 CLI compatibility broken by cli-gen migration by @sivchari in https://github.com/sivchari/kumo/pull/914
- release v0.28.1 by @sivchari in https://github.com/sivchari/kumo/pull/916

## [v0.28.0](https://github.com/sivchari/kumo/compare/v0.27.0...v0.28.0) - 2026-08-07
- feat(sfn): support Parallel and Map states with Retry and Catch by @sivchari in https://github.com/sivchari/kumo/pull/869
- feat(sfn): task and execution timeouts plus structural definition validation by @sivchari in https://github.com/sivchari/kumo/pull/872
- feat(sfn): distributed Map with ItemReader, ItemSelector, ItemBatcher, ResultWriter, and tolerated failures by @sivchari in https://github.com/sivchari/kumo/pull/873
- feat(sfn): complete the ASL input/output processing pipeline by @sivchari in https://github.com/sivchari/kumo/pull/874
- feat(sfn): callback tasks with task tokens and Activity support by @sivchari in https://github.com/sivchari/kumo/pull/875
- feat(sfn): nested executions, MapRun tracking, and remaining Map and Choice features by @sivchari in https://github.com/sivchari/kumo/pull/876
- fix(apigatewayv2): omit the $default stage segment from proxy event paths by @sivchari in https://github.com/sivchari/kumo/pull/877
- refactor(sfn): unify the duplicate JSONPath resolvers by @sivchari in https://github.com/sivchari/kumo/pull/878
- refactor(test): drop unit tests duplicated by golden integration tests by @sivchari in https://github.com/sivchari/kumo/pull/879
- refactor(test): share AWS client setup across integration tests by @sivchari in https://github.com/sivchari/kumo/pull/880
- refactor: drop comments that restate the code by @sivchari in https://github.com/sivchari/kumo/pull/881
- refactor(lambda): delegate writeJSONResponse to the shared implementation by @sivchari in https://github.com/sivchari/kumo/pull/882
- refactor: compress verbose comments in sfn and cloudcontrol by @sivchari in https://github.com/sivchari/kumo/pull/883
- refactor(service): migrate coded error types to service.CodedError (a-m) by @sivchari in https://github.com/sivchari/kumo/pull/884
- refactor(test): consolidate duplicated test helpers by @sivchari in https://github.com/sivchari/kumo/pull/885
- refactor(test): move s3 bucket website/lifecycle/logging/policy coverage to golden tests by @sivchari in https://github.com/sivchari/kumo/pull/886
- refactor(service): migrate coded error types to service.CodedError (n-z) by @sivchari in https://github.com/sivchari/kumo/pull/888
- refactor(service): normalize writeError signatures to (w, code, message, status) by @sivchari in https://github.com/sivchari/kumo/pull/889
- fix(test): wait for terminal state before asserting SFN DescribeExecution golden by @sivchari in https://github.com/sivchari/kumo/pull/890
- refactor(test): move iam role update and tagging coverage to golden tests by @sivchari in https://github.com/sivchari/kumo/pull/887
- refactor(test): move remaining s3 object and multipart coverage to golden tests by @sivchari in https://github.com/sivchari/kumo/pull/891
- refactor(service): add decode and required-field helpers in the densest packages by @sivchari in https://github.com/sivchari/kumo/pull/892
- refactor(test): move cloudfront public key and key group coverage to golden tests by @sivchari in https://github.com/sivchari/kumo/pull/893
- fix(s3): decode the xsi:type grantee attribute in PutObjectAcl by @sivchari in https://github.com/sivchari/kumo/pull/894
- refactor(test): move sesv2 email template and elbv2 tag coverage to golden tests by @sivchari in https://github.com/sivchari/kumo/pull/895
- refactor(test): cover execute-api event shape with golden tests by @sivchari in https://github.com/sivchari/kumo/pull/896
- refactor(service): extend decode and required-field helpers to the next tier by @sivchari in https://github.com/sivchari/kumo/pull/897
- feat(cli-gen): add the CLI command generator core by @sivchari in https://github.com/sivchari/kumo/pull/898
- feat(cli): replace hand-written service commands with cli-gen output by @sivchari in https://github.com/sivchari/kumo/pull/899
- feat(cli): generate commands for sts, ssm, secretsmanager, and sns by @sivchari in https://github.com/sivchari/kumo/pull/900
- feat(cli): generate commands for cloudwatchlogs, sfn, iam, and cloudformation by @sivchari in https://github.com/sivchari/kumo/pull/901
- test(cli): add an end-to-end golden harness for generated CLI commands by @sivchari in https://github.com/sivchari/kumo/pull/902
- fix(test): isolate the lambda invoker test from the shared default transport by @sivchari in https://github.com/sivchari/kumo/pull/903
- feat(cli): support DynamoDB item commands via a DynamoDB-JSON decoder by @sivchari in https://github.com/sivchari/kumo/pull/904
- feat(cli): generate commands for ec2, ecr, ecs, cloudwatch, dynamodbstreams, and firehose by @sivchari in https://github.com/sivchari/kumo/pull/905
- feat(cli): add lambda commands by @sivchari in https://github.com/sivchari/kumo/pull/906
- feat(cli): add sesv2, route53, and cloudfront commands by @sivchari in https://github.com/sivchari/kumo/pull/907
- feat(cli-gen): add a coverage report and document the generator workflow by @sivchari in https://github.com/sivchari/kumo/pull/908
- release v0.28.0 by @sivchari in https://github.com/sivchari/kumo/pull/911

## [v0.27.0](https://github.com/sivchari/kumo/compare/v0.26.0...v0.27.0) - 2026-07-28
- test(lambda): cover event source mapping UUID path prefixes by @yhay81 in https://github.com/sivchari/kumo/pull/851
- fix(messaging): validate SNS and SQS names by @mizchi in https://github.com/sivchari/kumo/pull/683
- Fix DynamoDB key attribute updates by @mizchi in https://github.com/sivchari/kumo/pull/673
- test(integration): terraform / opentofu provider compatibility scaffold by @mizchi in https://github.com/sivchari/kumo/pull/589
- fix(kinesis): validate CreateStream inputs by @mizchi in https://github.com/sivchari/kumo/pull/687
- fix: persist create-time tags for DynamoDB, EventBridge, and SNS by @sivchari in https://github.com/sivchari/kumo/pull/856
- Reject empty S3 multipart completion by @mizchi in https://github.com/sivchari/kumo/pull/675
- fix(s3): return bucket notification config by @mizchi in https://github.com/sivchari/kumo/pull/695
- feat(aps): Amazon Managed Prometheus emulation with data-plane passthrough by @mizchi in https://github.com/sivchari/kumo/pull/582
- fix(s3): version completed multipart uploads by @mizchi in https://github.com/sivchari/kumo/pull/697
- test(terraform): restructure e2e into conflict-free fixture directories by @sivchari in https://github.com/sivchari/kumo/pull/857
- fix(dynamodb): always include requested tables in BatchGetItem Responses by @myohei in https://github.com/sivchari/kumo/pull/855
- fix(sfn): lowercase execution ARN segment and report States.Runtime for engine failures by @sivchari in https://github.com/sivchari/kumo/pull/863
- fix(dynamodb): apply Limit to evaluated items before FilterExpression by @sivchari in https://github.com/sivchari/kumo/pull/864
- fix(lambda): serialize sync and async invocations per function by @sivchari in https://github.com/sivchari/kumo/pull/865
- feat(apigatewayv2): emulate JWT authorizers for HTTP APIs by @sivchari in https://github.com/sivchari/kumo/pull/866
- feat(sfn): execute Choice, Wait, Succeed, and Fail states and plain Lambda ARN tasks by @sivchari in https://github.com/sivchari/kumo/pull/867
- release v0.27.0 by @sivchari in https://github.com/sivchari/kumo/pull/868

## [v0.26.0](https://github.com/sivchari/kumo/compare/v0.25.3...v0.26.0) - 2026-07-23
- fix(apigateway): inject stage variables into Lambda proxy events by @wakame1367 in https://github.com/sivchari/kumo/pull/836
- fix(sts): derive AssumedRoleUser ARN from the requested RoleArn by @wakame1367 in https://github.com/sivchari/kumo/pull/837
- fix(sns): forward message attributes on RawMessageDelivery and log delivery failures by @wakame1367 in https://github.com/sivchari/kumo/pull/838
- fix(eventbridge): cap DeliveredEvents and exclude it from the snapshot by @wakame1367 in https://github.com/sivchari/kumo/pull/839
- fix(lambda): queue async Event invocations for Runtime API functions by @wakame1367 in https://github.com/sivchari/kumo/pull/840
- fix(s3): preserve SSE and metadata through CopyObject and multipart uploads by @wakame1367 in https://github.com/sivchari/kumo/pull/841
- feat(s3): invoke Lambda on ObjectCreated events via LambdaFunctionConfiguration by @wakame1367 in https://github.com/sivchari/kumo/pull/842
- test: assert on real values in sts/s3 golden tests instead of ignoring them by @sivchari in https://github.com/sivchari/kumo/pull/844
- fix(sns): use slog.Error instead of slog.Default().Error() by @sivchari in https://github.com/sivchari/kumo/pull/845
- fix(s3): apply bucket default encryption to PutObject and CreateMultipartUpload by @sivchari in https://github.com/sivchari/kumo/pull/846
- test: assert stageVariables are injected into the Lambda proxy event by @sivchari in https://github.com/sivchari/kumo/pull/847
- test: add SNS to SQS raw-delivery attribute-forwarding integration test by @sivchari in https://github.com/sivchari/kumo/pull/848
- test: add S3 to Lambda notification integration test by @sivchari in https://github.com/sivchari/kumo/pull/849
- fix(s3): initialize MultipartUploads map for restored buckets by @shiv3 in https://github.com/sivchari/kumo/pull/852
- release v0.26.0 by @sivchari in https://github.com/sivchari/kumo/pull/853

## [v0.25.3](https://github.com/sivchari/kumo/compare/v0.25.2...v0.25.3) - 2026-06-18
- fix testcase by @sivchari in https://github.com/sivchari/kumo/pull/821
- fix(s3): externalize object bodies from snapshot to bound persistence memory by @sivchari in https://github.com/sivchari/kumo/pull/823
- release v0.25.3 by @sivchari in https://github.com/sivchari/kumo/pull/824

## [v0.25.2](https://github.com/sivchari/kumo/compare/v0.25.1...v0.25.2) - 2026-06-15
- fix(dynamodb): fail closed on unparseable FilterExpression and implement IN by @wakame1367 in https://github.com/sivchari/kumo/pull/808
- fix(dynamodb): fail closed on KeyConditionExpression and implement attribute_type by @sivchari in https://github.com/sivchari/kumo/pull/810
- refactor(dynamodb): simplify storage/expression functions to drop complexity nolints by @sivchari in https://github.com/sivchari/kumo/pull/811
- refactor: simplify service handlers to drop complexity nolints by @sivchari in https://github.com/sivchari/kumo/pull/812
- refactor: consolidate duplicated readJSONRequest into service.ReadJSONRequest by @sivchari in https://github.com/sivchari/kumo/pull/813
- refactor: consolidate writeJSONResponse into service.WriteJSONResponse by @sivchari in https://github.com/sivchari/kumo/pull/814
- refactor: share identical ServiceError via service.CodedError alias by @sivchari in https://github.com/sivchari/kumo/pull/815
- fix(eventbridge): expand InvocationEndpoint path parameters on API destination delivery by @sivchari in https://github.com/sivchari/kumo/pull/817
- refactor: consolidate JSON-protocol writeError into service.WriteJSONError by @sivchari in https://github.com/sivchari/kumo/pull/818
- fix(json): emit lowercase "message" in error responses for 4 services by @sivchari in https://github.com/sivchari/kumo/pull/819
- release v0.25.2 by @sivchari in https://github.com/sivchari/kumo/pull/820

## [v0.25.1](https://github.com/sivchari/kumo/compare/v0.25.0...v0.25.1) - 2026-06-11
- feat(readme): auto-generate Supported Services catalog from service metadata by @sivchari in https://github.com/sivchari/kumo/pull/801
- fix(ci): improve govulncheck output parsing with JSON and reachability filter by @sivchari in https://github.com/sivchari/kumo/pull/805
- fix(lambda): queue async Event invocations with retry instead of fire-and-forget by @sivchari in https://github.com/sivchari/kumo/pull/804
- release v0.25.1 by @sivchari in https://github.com/sivchari/kumo/pull/806

## [v0.25.0](https://github.com/sivchari/kumo/compare/v0.24.1...v0.25.0) - 2026-06-04
- feat(apigatewayv2): implement API Gateway v2 (HTTP API) CRUD by @sivchari in https://github.com/sivchari/kumo/pull/772
- feat(apigateway): execute-api invoke for deployed stages (v1 + v2) by @sivchari in https://github.com/sivchari/kumo/pull/773
- feat(lambda): kumo-native Lambda Runtime API (run lambda.Start without RIE) by @sivchari in https://github.com/sivchari/kumo/pull/776
- feat(s3): support browser-based POST Object (presigned POST) by @sivchari in https://github.com/sivchari/kumo/pull/777
- fix(storage): debounce snapshot persistence to stop OOM under write load by @sivchari in https://github.com/sivchari/kumo/pull/799
- release v0.25.0 by @sivchari in https://github.com/sivchari/kumo/pull/800

## [v0.24.1](https://github.com/sivchari/kumo/compare/v0.24.0...v0.24.1) - 2026-05-30
- fix(cloudfront): support SHA256 signed cookie/URL verification by @sivchari in https://github.com/sivchari/kumo/pull/768
- release v0.24.1 by @sivchari in https://github.com/sivchari/kumo/pull/770

## [v0.24.0](https://github.com/sivchari/kumo/compare/v0.23.1...v0.24.0) - 2026-05-29
- feat(kms): support Sign, Verify, GetPublicKey and asymmetric keys by @sivchari in https://github.com/sivchari/kumo/pull/765
- release v0.24.0 by @sivchari in https://github.com/sivchari/kumo/pull/766

## [v0.23.1](https://github.com/sivchari/kumo/compare/v0.23.0...v0.23.1) - 2026-05-28
- fix(dynamodb): accept space-separated values for --key-schema and --attribute-definitions by @hirasawayuki in https://github.com/sivchari/kumo/pull/761
- fix(dynamodb): support legacy KeyConditions in Query by @sivchari in https://github.com/sivchari/kumo/pull/763
- release v0.23.1 by @sivchari in https://github.com/sivchari/kumo/pull/764

## [v0.23.0](https://github.com/sivchari/kumo/compare/v0.22.0...v0.23.0) - 2026-05-28
- feat(cloudfront): Signed Cookie / Signed URL verification on Edge proxy by @sivchari in https://github.com/sivchari/kumo/pull/758
- release v0.23.0 by @sivchari in https://github.com/sivchari/kumo/pull/760

## [v0.22.0](https://github.com/sivchari/kumo/compare/v0.21.0...v0.22.0) - 2026-05-26
- Fix DynamoDB UpdateExpression invalid UTF-8 panic by @mizchi in https://github.com/sivchari/kumo/pull/674
- fix(s3): reject unordered multipart completion by @mizchi in https://github.com/sivchari/kumo/pull/680
- fix(range): reject suffix ranges on empty bodies by @mizchi in https://github.com/sivchari/kumo/pull/681
- Add fuzz coverage for S3 and DynamoDB edge cases by @mizchi in https://github.com/sivchari/kumo/pull/669
- fix(dynamodb): partition parallel scan segments by @mizchi in https://github.com/sivchari/kumo/pull/700
- fix(dynamodb): apply projection expressions to reads by @mizchi in https://github.com/sivchari/kumo/pull/699
- fix(s3): honor copy source version id by @mizchi in https://github.com/sivchari/kumo/pull/693
- fix(kinesis): validate record key inputs by @mizchi in https://github.com/sivchari/kumo/pull/685
- Proposal: env-var endpoint passthrough for RDS (and a model for ElastiCache / AMP / MSK / …) by @mizchi in https://github.com/sivchari/kumo/pull/579
- fix(s3): fix fuzz test build failure for parseCopySource by @sivchari in https://github.com/sivchari/kumo/pull/730
- delete tflog by @sivchari in https://github.com/sivchari/kumo/pull/733
- fix(s3): reduce CopyObject function length to satisfy funlen linter by @sivchari in https://github.com/sivchari/kumo/pull/731
- chore: add lefthook for pre-commit and pre-push hooks by @sivchari in https://github.com/sivchari/kumo/pull/735
- add toolchain by @sivchari in https://github.com/sivchari/kumo/pull/738
- delete integration test task by @sivchari in https://github.com/sivchari/kumo/pull/739
- feat(ssm): implement tag operations with storage persistence by @sivchari in https://github.com/sivchari/kumo/pull/732
- feat(eventbridge): implement tag operations with storage persistence by @sivchari in https://github.com/sivchari/kumo/pull/734
- feat(glue): implement tag operations with storage persistence by @sivchari in https://github.com/sivchari/kumo/pull/737
- feat(route53): implement tag operations with storage persistence by @sivchari in https://github.com/sivchari/kumo/pull/740
- feat(kms): implement policy and tag operations with storage persistence by @sivchari in https://github.com/sivchari/kumo/pull/741
- feat(lambda): implement tag and permission operations with storage persistence by @sivchari in https://github.com/sivchari/kumo/pull/742
- feat(cloudwatch): implement tag operations with storage persistence by @sivchari in https://github.com/sivchari/kumo/pull/743
- feat(sfn): implement tag and validation operations with storage persistence by @sivchari in https://github.com/sivchari/kumo/pull/744
- feat(secretsmanager): implement resource policy operations with storage persistence by @sivchari in https://github.com/sivchari/kumo/pull/745
- feat(dynamodb): implement tag and backup operations with storage persistence by @sivchari in https://github.com/sivchari/kumo/pull/746
- feat(cognito): implement MFA config operations with storage persistence by @sivchari in https://github.com/sivchari/kumo/pull/747
- ci(fuzz): add daily fuzzing CI workflow by @sivchari in https://github.com/sivchari/kumo/pull/748
- test(dynamodbstreams): add integration test by @sivchari in https://github.com/sivchari/kumo/pull/749
- refactor: eliminate hardcoded magic strings across services by @sivchari in https://github.com/sivchari/kumo/pull/751
- fix(ci): improve fuzz workflow and fix dynamodbstreams golden test by @sivchari in https://github.com/sivchari/kumo/pull/752
- feat: add write-through persistence to all services by @sivchari in https://github.com/sivchari/kumo/pull/753
- fix(s3): honor CopyObject tagging directive by @mizchi in https://github.com/sivchari/kumo/pull/691
- fix(dynamodb): validate key schema and write actions by @mizchi in https://github.com/sivchari/kumo/pull/679
- feat(cloudfront): PublicKey + KeyGroup CRUD (signed URL building blocks) by @mizchi in https://github.com/sivchari/kumo/pull/586
- fix(s3): honor CopyObject metadata directive by @mizchi in https://github.com/sivchari/kumo/pull/689
- fix(server): normalize AWS service name from User-Agent by @OliveiraNt in https://github.com/sivchari/kumo/pull/755
- feat(sesv2): EmailTemplate CRUD + SendBulkEmail by @hc100 in https://github.com/sivchari/kumo/pull/720
- ci(govulncheck): add daily vulnerability scan and pin toolchain by @sivchari in https://github.com/sivchari/kumo/pull/756
- release v0.22.0 by @sivchari in https://github.com/sivchari/kumo/pull/757

## [v0.21.0](https://github.com/sivchari/kumo/compare/v0.20.0...v0.21.0) - 2026-05-18
- feat(ssm): no-op stubs for ListTagsForResource / AddTagsToResource / RemoveTagsFromResource by @sivchari in https://github.com/sivchari/kumo/pull/626
- feat(sqs): support Policy attribute in SetQueueAttributes / GetQueueAttributes by @sivchari in https://github.com/sivchari/kumo/pull/627
- feat(sns): implement GetSubscriptionAttributes by @sivchari in https://github.com/sivchari/kumo/pull/632
- fix(kms): store key policy in CreateKey and PutKeyPolicy by @sivchari in https://github.com/sivchari/kumo/pull/633
- fix(s3): implement GetBucketCors handler by @sivchari in https://github.com/sivchari/kumo/pull/634
- fix(ssm): implement ParameterFilters in DescribeParameters by @sivchari in https://github.com/sivchari/kumo/pull/636
- feat(sns): implement SetSubscriptionAttributes by @sivchari in https://github.com/sivchari/kumo/pull/639
- feat(dynamodb): no-op stub for UpdateTable by @sivchari in https://github.com/sivchari/kumo/pull/640
- feat(elbv2): empty-payload stubs for read-only metadata APIs by @mizchi in https://github.com/sivchari/kumo/pull/567
- feat(cloudcontrol): AWS Cloud Control API + S3 Bucket / EC2 VPC+Subnet / IAM Role by @mizchi in https://github.com/sivchari/kumo/pull/569
- feat(cloudfront): RFC 9111-conformant edge cache layer (Cache-Control / Vary / Range / revalidation / swr) by @mizchi in https://github.com/sivchari/kumo/pull/583
- feat(dynamodb): support StreamSpecification in CreateTable and TableDescription by @sivchari in https://github.com/sivchari/kumo/pull/642
- fix(lambda): add GetFunctionConfiguration route by @sivchari in https://github.com/sivchari/kumo/pull/657
- feat(sqs): implement ChangeMessageVisibility and ChangeMessageVisibilityBatch by @sivchari in https://github.com/sivchari/kumo/pull/658
- feat(cloudwatch): implement SetAlarmState by @sivchari in https://github.com/sivchari/kumo/pull/660
- fix(sqs): allow batch receive of multiple FIFO messages from same group by @sivchari in https://github.com/sivchari/kumo/pull/662
- fix(sns): pass MessageGroupId and MessageDeduplicationId to SQS on FIFO publish by @sivchari in https://github.com/sivchari/kumo/pull/663
- feat(kinesis): implement DescribeStreamSummary by @sivchari in https://github.com/sivchari/kumo/pull/659
- fix(s3): support x-amz-tagging header and SSE-KMS in PutObject by @sivchari in https://github.com/sivchari/kumo/pull/661
- fix(sqs): requeue messages after visibility timeout expires by @sivchari in https://github.com/sivchari/kumo/pull/701
- feat(eventbridge): implement InputTransformer for event targets by @sivchari in https://github.com/sivchari/kumo/pull/702
- feat(s3): deliver ObjectCreated notifications to SQS queues by @sivchari in https://github.com/sivchari/kumo/pull/703
- feat(sfn): implement state machine execution engine by @sivchari in https://github.com/sivchari/kumo/pull/705
- feat(ses): add SES v1 Query protocol service by @sivchari in https://github.com/sivchari/kumo/pull/704
- fix(ses): use /_aws/ses mailbox endpoint matching harness convention by @sivchari in https://github.com/sivchari/kumo/pull/706
- fix(sqs): accept numeric maxReceiveCount in RedrivePolicy and notify DLQ on redrive by @sivchari in https://github.com/sivchari/kumo/pull/717
- feat(cloudwatch): notify SNS action targets on alarm state change by @sivchari in https://github.com/sivchari/kumo/pull/719
- fix(sns): evaluate FilterPolicy before delivering messages to subscriptions by @sivchari in https://github.com/sivchari/kumo/pull/718
- fix(lambda): echo payload on Invoke and fix EventSourceMapping UUID extraction by @sivchari in https://github.com/sivchari/kumo/pull/716
- fix(s3): implement ListObjectsV2 pagination with MaxKeys and ContinuationToken by @sivchari in https://github.com/sivchari/kumo/pull/715
- feat(lambda): implement AddPermission, RemovePermission, and ListTags by @sivchari in https://github.com/sivchari/kumo/pull/721
- fix(sns): parse MessageAttributes from Query protocol and support RawMessageDelivery by @sivchari in https://github.com/sivchari/kumo/pull/722
- feat(dynamodbstreams): add DynamoDB Streams service with cross-service event emission by @sivchari in https://github.com/sivchari/kumo/pull/723
- fix(awsquery): convert non-string attribute values in flattenAttributes by @sivchari in https://github.com/sivchari/kumo/pull/724
- fix(eventbridge): respect AWS_DEFAULT_REGION and resolve API destinations tolerantly by @tak848 in https://github.com/sivchari/kumo/pull/726
- release v0.21.0 by @sivchari in https://github.com/sivchari/kumo/pull/727

## [v0.20.0](https://github.com/sivchari/kumo/compare/v0.19.0...v0.20.0) - 2026-05-12
- feat(s3): PutBucketLogging / GetBucketLogging by @mizchi in https://github.com/sivchari/kumo/pull/577
- feat(apigateway): bare-prefix routes + DeleteMethod + path-extract fix by @mizchi in https://github.com/sivchari/kumo/pull/602
- feat(server): KUMO_PPROF and KUMO_LOG_LEVEL env knobs by @mizchi in https://github.com/sivchari/kumo/pull/609
- feat(s3): conditional requests + presigned response-* overrides + ListObjectsV1 + Object ACL by @mizchi in https://github.com/sivchari/kumo/pull/587
- feat(eventbridge): Lambda targets + content filters + tag stubs by @mizchi in https://github.com/sivchari/kumo/pull/591
- fix(sqs): avoid nil map panic in ReceiveMessage after persisted reload by @hirasawayuki in https://github.com/sivchari/kumo/pull/624
- fix(dynamodb): cli accepts object form for --local/global-secondary-indexes by @hirasawayuki in https://github.com/sivchari/kumo/pull/623
- fix(s3): decode URL-encoded x-amz-copy-source before parsing by @hc100 in https://github.com/sivchari/kumo/pull/617
- feat(s3): BucketWebsite + BucketLifecycle + Object Restore by @mizchi in https://github.com/sivchari/kumo/pull/588
- release v0.20.0 by @sivchari in https://github.com/sivchari/kumo/pull/625

## [v0.19.0](https://github.com/sivchari/kumo/compare/v0.18.2...v0.19.0) - 2026-05-11
- feat(ec2): implement CreateTags / DeleteTags / DescribeTags by @mizchi in https://github.com/sivchari/kumo/pull/547
- feat(iam): inline role policies, ListAttachedRolePolicies, OIDC provider by @mizchi in https://github.com/sivchari/kumo/pull/548
- feat(s3): PublicAccessBlock and BucketEncryption by @mizchi in https://github.com/sivchari/kumo/pull/549
- fix(ec2): correct InvalidRouteTableID.NotFound error code casing by @mizchi in https://github.com/sivchari/kumo/pull/550
- feat(elbv2): listener rule lifecycle (Create/Describe/Modify/Delete + SetRulePriorities) by @mizchi in https://github.com/sivchari/kumo/pull/556
- fix(elbv2): parse Targets.member.N from form in RegisterTargets / DeregisterTargets by @mizchi in https://github.com/sivchari/kumo/pull/559
- feat(route53): ListHostedZonesByName by @mizchi in https://github.com/sivchari/kumo/pull/560
- feat(logs): PutRetentionPolicy / DeleteRetentionPolicy by @mizchi in https://github.com/sivchari/kumo/pull/561
- feat(ecr): PutLifecyclePolicy / GetLifecyclePolicy / DeleteLifecyclePolicy by @mizchi in https://github.com/sivchari/kumo/pull/562
- fix(ec2): sort DescribeTags response for deterministic ordering by @sivchari in https://github.com/sivchari/kumo/pull/564
- feat(ec2): tags-on-create via TagSpecifications on Create* actions by @mizchi in https://github.com/sivchari/kumo/pull/553
- feat(iam): instance profile lifecycle (Create/Get/Delete/List + AddRole/RemoveRole) by @mizchi in https://github.com/sivchari/kumo/pull/555
- feat(elbv2): LoadBalancer / TargetGroup attribute APIs (Modify/Describe) by @mizchi in https://github.com/sivchari/kumo/pull/557
- feat(s3): default-response stubs for unconfigured bucket sub-resources by @mizchi in https://github.com/sivchari/kumo/pull/552
- feat(elbv2): DescribeListeners / ModifyListener / DescribeTargetHealth by @mizchi in https://github.com/sivchari/kumo/pull/558
- feat(ecr): no-op stubs for ListTagsForResource / TagResource / UntagResource by @mizchi in https://github.com/sivchari/kumo/pull/565
- feat(logs): no-op stubs for ListTagsForResource / TagResource / UntagResource by @mizchi in https://github.com/sivchari/kumo/pull/566
- feat(ec2): VPC/Subnet attribute mutation (Modify/Describe) by @mizchi in https://github.com/sivchari/kumo/pull/554
- fix(elbv2): align listener-rule wire format with AWS (ARN segment + condition typed configs) by @mizchi in https://github.com/sivchari/kumo/pull/568
- fix(server): honor KUMO_HOST/KUMO_PORT and --host/--port by @izumin5210 in https://github.com/sivchari/kumo/pull/612
- fix(server): path-prefix boundary + AWS S3 virtual-hosted-style support by @mizchi in https://github.com/sivchari/kumo/pull/574
- perf(dynamodb): cache key once for Scan sort + pagination (~1.7x) by @mizchi in https://github.com/sivchari/kumo/pull/608
- feat(s3): PutBucketPolicy / GetBucketPolicy / DeleteBucketPolicy by @mizchi in https://github.com/sivchari/kumo/pull/576
- feat(s3): GetObject Range support + UploadPartCopy by @mizchi in https://github.com/sivchari/kumo/pull/584
- feat(ec2): real RevokeSecurityGroupIngress / RevokeSecurityGroupEgress by @mizchi in https://github.com/sivchari/kumo/pull/575
- fix(ec2): make terraform destroy work for IGW + subnet by @mizchi in https://github.com/sivchari/kumo/pull/596
- feat(iam): UpdateRole / UpdateAssumeRolePolicy / TagRole + unified Query dispatcher by @mizchi in https://github.com/sivchari/kumo/pull/578
- feat(elbv2): weighted forward (TargetGroupTuples) for ALB canary / blue-green by @mizchi in https://github.com/sivchari/kumo/pull/570
- feat(dynamodb): no-op stubs for ListTagsOfResource / Tag / Untag / DescribeContinuousBackups by @mizchi in https://github.com/sivchari/kumo/pull/590
- feat(secretsmanager): GetResourcePolicy / Put / Delete stubs by @mizchi in https://github.com/sivchari/kumo/pull/592
- feat(kms): GetKeyPolicy / ListResourceTags / GetKeyRotationStatus stubs by @mizchi in https://github.com/sivchari/kumo/pull/593
- feat(sfn): ValidateStateMachineDefinition + Versions/Aliases/Tags stubs by @mizchi in https://github.com/sivchari/kumo/pull/594
- feat(route53): ListTagsForResource / ChangeTagsForResource stubs by @mizchi in https://github.com/sivchari/kumo/pull/597
- feat(glue): GetTags / TagResource / UntagResource stubs by @mizchi in https://github.com/sivchari/kumo/pull/599
- feat(sns): GetTopicAttributes / SetTopicAttributes / Tag stubs by @mizchi in https://github.com/sivchari/kumo/pull/595
- feat(cloudwatch): register Query dispatcher + XML responses + tag stubs by @mizchi in https://github.com/sivchari/kumo/pull/600
- fix(lambda): terraform path-extract + refresh stubs + InvokeEndpoint-less stub-mode by @mizchi in https://github.com/sivchari/kumo/pull/601
- feat(cognito): populate UserPool refresh fields + GetUserPoolMfaConfig stub by @mizchi in https://github.com/sivchari/kumo/pull/603
- fix(server): wire SNS topic SQS subscriptions to actually deliver messages by @mizchi in https://github.com/sivchari/kumo/pull/604
- fix(sqs): enforce message group lock for FIFO queues by @sivchari in https://github.com/sivchari/kumo/pull/613
- release v0.19.0 by @sivchari in https://github.com/sivchari/kumo/pull/614

## [v0.18.2](https://github.com/sivchari/kumo/compare/v0.18.1...v0.18.2) - 2026-05-08
- fix(s3): clean URL path to prevent 301 redirects and sort GetObjectTagging response by @sivchari in https://github.com/sivchari/kumo/pull/545
- release v0.18.2 by @sivchari in https://github.com/sivchari/kumo/pull/544

## [v0.18.1](https://github.com/sivchari/kumo/compare/v0.18.0...v0.18.1) - 2026-05-08
- fix(dynamodb): return HTTP 400 for ConditionalCheckFailedException by @sivchari in https://github.com/sivchari/kumo/pull/541
- release v0.18.1 by @sivchari in https://github.com/sivchari/kumo/pull/542

## [v0.18.0](https://github.com/sivchari/kumo/compare/v0.17.2...v0.18.0) - 2026-05-07
- sort changelog by @sivchari in https://github.com/sivchari/kumo/pull/536
- ci: replace manual actions/cache with setup-go built-in cache by @sivchari in https://github.com/sivchari/kumo/pull/538
- feat(s3): implement PutObjectTagging and GetObjectTagging by @sivchari in https://github.com/sivchari/kumo/pull/539
- release v0.18.0 by @sivchari in https://github.com/sivchari/kumo/pull/540

## [v0.17.2](https://github.com/sivchari/kumo/compare/v0.17.1...v0.17.2) - 2026-05-07
- feat(secretsmanager): support partial ARN lookup per AWS spec by @sivchari in https://github.com/sivchari/kumo/pull/523
- re-run v0.17.2 release by @sivchari in https://github.com/sivchari/kumo/pull/531
- ci: add Go module cache to lint and integration test workflows by @sivchari in https://github.com/sivchari/kumo/pull/534


## [v0.17.1](https://github.com/sivchari/kumo/compare/v0.17.0...v0.17.1) - 2026-05-07
- fix(dynamodb): apply KeyConditionExpression range key filter and add BETWEEN by @sivchari in https://github.com/sivchari/kumo/pull/521

## [v0.17.0](https://github.com/sivchari/kumo/compare/v0.16.1...v0.17.0) - 2026-05-07
- feat(dynamodb): support arithmetic expressions in SET clause by @sivchari in https://github.com/sivchari/kumo/pull/510
- fix(secretsmanager): support partial ARN lookup and use AWS_DEFAULT_REGION by @sivchari in https://github.com/sivchari/kumo/pull/514
- feat(sqs): implement long polling for ReceiveMessage by @sivchari in https://github.com/sivchari/kumo/pull/515
- feat(sfn): add SendTaskSuccess, SendTaskFailure, SendTaskHeartbeat stubs by @sivchari in https://github.com/sivchari/kumo/pull/516
- fix(secretsmanager): remove partial ARN match for AWS compatibility by @sivchari in https://github.com/sivchari/kumo/pull/518
- fix(sfn,lambda): use AWS_DEFAULT_REGION and fix Lambda routing by @sivchari in https://github.com/sivchari/kumo/pull/520
- release v0.17.0 by @sivchari in https://github.com/sivchari/kumo/pull/519

## [v0.16.1](https://github.com/sivchari/kumo/compare/v0.16.0...v0.16.1) - 2026-05-01
- fix(dynamodb): sort Query results by sort key and fix MarshalJSON for Item type by @sivchari in https://github.com/sivchari/kumo/pull/507

## [v0.16.0](https://github.com/sivchari/kumo/compare/v0.15.0...v0.16.0) - 2026-05-01
- feat(cli): add ACM subcommands by @sivchari in https://github.com/sivchari/kumo/pull/497
- feat(cli): add Amplify subcommands by @sivchari in https://github.com/sivchari/kumo/pull/499
- feat(cli): add API Gateway subcommands by @sivchari in https://github.com/sivchari/kumo/pull/500
- feat(cli): add App Mesh subcommands by @sivchari in https://github.com/sivchari/kumo/pull/501
- feat(cli): add AppSync subcommands by @sivchari in https://github.com/sivchari/kumo/pull/502
- feat(cli): add Athena subcommands by @sivchari in https://github.com/sivchari/kumo/pull/503
- feat(cli): add Backup subcommands by @sivchari in https://github.com/sivchari/kumo/pull/504
- feat(dynamodb): support legacy AttributeUpdates in UpdateItem by @sivchari in https://github.com/sivchari/kumo/pull/505
- release v0.16.0 by @sivchari in https://github.com/sivchari/kumo/pull/506

## [v0.15.0](https://github.com/sivchari/kumo/compare/v0.14.3...v0.15.0) - 2026-04-30
- feat(cli): add AWS-compatible CLI subcommands for resource management by @sivchari in https://github.com/sivchari/kumo/pull/494
- release v0.15.0 by @sivchari in https://github.com/sivchari/kumo/pull/496

## [v0.14.3](https://github.com/sivchari/kumo/compare/v0.14.2...v0.14.3) - 2026-04-30
- fix(dynamodb): use pointer types for M and L fields in AttributeValue by @sivchari in https://github.com/sivchari/kumo/pull/491
- release v0.14.3 by @sivchari in https://github.com/sivchari/kumo/pull/492

## [v0.14.2](https://github.com/sivchari/kumo/compare/v0.14.1...v0.14.2) - 2026-04-30
- fix(dynamodb): preserve empty lists/maps/sets in AttributeValue serialization by @sivchari in https://github.com/sivchari/kumo/pull/488
- release v0.14.2 by @sivchari in https://github.com/sivchari/kumo/pull/489

## [v0.14.1](https://github.com/sivchari/kumo/compare/v0.14.0...v0.14.1) - 2026-04-30
- fix(dynamodb): handle space between function name and parenthesis in ConditionExpression by @sivchari in https://github.com/sivchari/kumo/pull/484
- fix(server): fallback Query protocol routing when User-Agent lacks service identifier by @sivchari in https://github.com/sivchari/kumo/pull/483
- fix(eventbridge): accept epoch seconds in PutEvents Time field by @sivchari in https://github.com/sivchari/kumo/pull/485
- release v0.14.1 by @sivchari in https://github.com/sivchari/kumo/pull/487

## [v0.14.0](https://github.com/sivchari/kumo/compare/v0.13.0...v0.14.0) - 2026-04-28
- feat(s3): implement CopyObject by @sivchari in https://github.com/sivchari/kumo/pull/480
- release v0.14.0 by @sivchari in https://github.com/sivchari/kumo/pull/482

## [v0.13.0](https://github.com/sivchari/kumo/compare/v0.12.0...v0.13.0) - 2026-04-28
- fix(cognito): generate valid UserPoolId format by @sivchari in https://github.com/sivchari/kumo/pull/471
- feat(sesv2): support reading sent email HTML body by @sivchari in https://github.com/sivchari/kumo/pull/472
- feat(eventbridge): deliver events to SQS targets and apply InputPath by @sivchari in https://github.com/sivchari/kumo/pull/474
- docs: rename awsim to kumo in CONTRIBUTING.md by @v420v in https://github.com/sivchari/kumo/pull/475
- feat(s3): emit EventBridge events on PutObject and store notification/CORS config by @sivchari in https://github.com/sivchari/kumo/pull/476
- feat(s3): add CORS response headers and OPTIONS preflight support by @sivchari in https://github.com/sivchari/kumo/pull/477
- release v0.13.0 by @sivchari in https://github.com/sivchari/kumo/pull/479

## [v0.12.0](https://github.com/sivchari/kumo/compare/v0.11.0...v0.12.0) - 2026-04-23
- feat: support EmailContent.Raw in SES v2 SendEmail by @sivchari in https://github.com/sivchari/kumo/pull/450
- feat: allow raw email submission without explicit Destination by @sivchari in https://github.com/sivchari/kumo/pull/453
- feat: support init directory execution on startup by @sivchari in https://github.com/sivchari/kumo/pull/461
- feat(dynamodb): support ADD and DELETE clauses in UpdateItem by @sivchari in https://github.com/sivchari/kumo/pull/462
- feat(dynamodb): support Local Secondary Index (LSI) by @sivchari in https://github.com/sivchari/kumo/pull/463
- feat(dynamodb): support TTL auto-deletion of expired items by @sivchari in https://github.com/sivchari/kumo/pull/464
- feat(eventbridge): support API Destinations with actual HTTP delivery by @sivchari in https://github.com/sivchari/kumo/pull/465
- feat(sqs): support RedrivePolicy (Dead Letter Queue) by @sivchari in https://github.com/sivchari/kumo/pull/466
- feat(s3): stub support for PutBucketNotificationConfiguration and PutBucketCors by @sivchari in https://github.com/sivchari/kumo/pull/467
- release v0.12.0 by @sivchari in https://github.com/sivchari/kumo/pull/468

## [v0.11.0](https://github.com/sivchari/kumo/compare/v0.10.0...v0.11.0) - 2026-04-22
- feat: add DynamoDB ConditionExpression support by @sivchari in https://github.com/sivchari/kumo/pull/442
- feat: add EventBridge event pattern matching and delivery tracking by @sivchari in https://github.com/sivchari/kumo/pull/445
- feat: add DynamoDB TransactWriteItems/TransactGetItems support by @sivchari in https://github.com/sivchari/kumo/pull/448
- feat: add DynamoDB BatchWriteItem/BatchGetItem support by @sivchari in https://github.com/sivchari/kumo/pull/444
- feat: add DynamoDB Global Secondary Index (GSI) support by @sivchari in https://github.com/sivchari/kumo/pull/446
- release v0.11.0 by @sivchari in https://github.com/sivchari/kumo/pull/449

## [v0.10.0](https://github.com/sivchari/kumo/compare/v0.9.0...v0.10.0) - 2026-04-21
- feat(route53): add GetChange API by @apenney in https://github.com/sivchari/kumo/pull/430
- feat(sesv2): add kumo-specific endpoint to retrieve sent emails by @sivchari in https://github.com/sivchari/kumo/pull/432
- feat: add Pinpoint SMS Voice v2 service with SendTextMessage by @sivchari in https://github.com/sivchari/kumo/pull/434
- release v0.10.0 by @sivchari in https://github.com/sivchari/kumo/pull/435

## [v0.9.0](https://github.com/sivchari/kumo/compare/v0.8.0...v0.9.0) - 2026-04-16
- feat(sqs): add ListQueueTags, TagQueue, and UntagQueue actions by @kahirokunn in https://github.com/sivchari/kumo/pull/400
- feat(neptune): add Amazon Neptune service implementation by @sivchari in https://github.com/sivchari/kumo/pull/417
- fix(server): disambiguate Query protocol actions via User-Agent header by @sivchari in https://github.com/sivchari/kumo/pull/422
- fix(neptune): regenerate golden files after Query protocol routing fix by @sivchari in https://github.com/sivchari/kumo/pull/423
- feat(documentdb): add Amazon DocumentDB service implementation by @sivchari in https://github.com/sivchari/kumo/pull/424
- fix(ssm): return masked value for SecureString when WithDecryption is false by @sivchari in https://github.com/sivchari/kumo/pull/425
- ci: pin GitHub Actions with pinact by @sivchari in https://github.com/sivchari/kumo/pull/426
- feat(redshift): add Amazon Redshift service implementation by @sivchari in https://github.com/sivchari/kumo/pull/421
- feat(chart): add Helm chart for kumo by @kahirokunn in https://github.com/sivchari/kumo/pull/399
- release v0.9.0 by @sivchari in https://github.com/sivchari/kumo/pull/427
- Update chart by @sivchari in https://github.com/sivchari/kumo/pull/428

## [v0.8.0](https://github.com/sivchari/kumo/compare/v0.7.0...v0.8.0) - 2026-04-07
- feat(sqs): add DeleteMessageBatch action by @sivchari in https://github.com/sivchari/kumo/pull/395
- fix(sqs): resolve queue by URL path to handle hostname mismatch by @sivchari in https://github.com/sivchari/kumo/pull/394
- fix(docker): run as non-root user by @kahirokunn in https://github.com/sivchari/kumo/pull/398
- fix(server): use mime.ParseMediaType for Content-Type matching by @kahirokunn in https://github.com/sivchari/kumo/pull/397
- feat(location): add Amazon Location Service implementation by @sivchari in https://github.com/sivchari/kumo/pull/401
- feat(macie2): add Amazon Macie2 service implementation by @sivchari in https://github.com/sivchari/kumo/pull/402
- release v0.8.0 by @sivchari in https://github.com/sivchari/kumo/pull/403

## [v0.7.0](https://github.com/sivchari/kumo/compare/v0.6.0...v0.7.0) - 2026-03-31
- feat(s3): add DeleteObjects (multi-object delete) support by @sivchari in https://github.com/sivchari/kumo/pull/388
- feat(dynamodb): add UpdateTimeToLive and DescribeTimeToLive actions by @sivchari in https://github.com/sivchari/kumo/pull/389
- feat(sqs): add SendMessageBatch action by @sivchari in https://github.com/sivchari/kumo/pull/387
- fix(ssm): return parameters without leading slash in GetParametersByPath by @tchssk in https://github.com/sivchari/kumo/pull/386
- release v0.7.0 by @sivchari in https://github.com/sivchari/kumo/pull/391

## [v0.6.0](https://github.com/sivchari/kumo/compare/v0.5.4...v0.6.0) - 2026-03-27
- feat(storage): add optional persistent storage via KUMO_DATA_DIR by @sivchari in https://github.com/sivchari/kumo/pull/378
- feat(secretsmanager): add GetRandomPassword API by @sivchari in https://github.com/sivchari/kumo/pull/380
- release v0.6.0 by @sivchari in https://github.com/sivchari/kumo/pull/382
- feat(server): add API action name to request logs by @sivchari in https://github.com/sivchari/kumo/pull/381

## [v0.5.4](https://github.com/sivchari/kumo/compare/v0.5.3...v0.5.4) - 2026-03-24
- Fix/goreleaser cask token by @sivchari in https://github.com/sivchari/kumo/pull/373

## [v0.5.3](https://github.com/sivchari/kumo/compare/v0.5.2...v0.5.3) - 2026-03-24
- Fix/goreleaser cask token by @sivchari in https://github.com/sivchari/kumo/pull/371

## [v0.5.2](https://github.com/sivchari/kumo/compare/v0.5.1...v0.5.2) - 2026-03-24
- fix(ci): set repository token for homebrew cask in goreleaser by @sivchari in https://github.com/sivchari/kumo/pull/369

## [v0.5.1](https://github.com/sivchari/kumo/compare/v0.5.0...v0.5.1) - 2026-03-24
- fix(ci): add HOMEBREW_TAP_GITHUB_TOKEN for goreleaser by @sivchari in https://github.com/sivchari/kumo/pull/367

## [v0.5.0](https://github.com/sivchari/kumo/compare/v0.4.0...v0.5.0) - 2026-03-24
- test(integration): migrate all integration tests to golden test pattern by @sivchari in https://github.com/sivchari/kumo/pull/359
- feat: expose public Go API for in-process testing by @sivchari in https://github.com/sivchari/kumo/pull/361
- rename: awsim to kumo by @sivchari in https://github.com/sivchari/kumo/pull/362
- fix: regenerate golden files after rename to kumo by @sivchari in https://github.com/sivchari/kumo/pull/363
- feat: add Homebrew tap support via goreleaser by @sivchari in https://github.com/sivchari/kumo/pull/364
- release v0.5.0 by @sivchari in https://github.com/sivchari/kumo/pull/365

## [v0.4.0](https://github.com/sivchari/awsim/compare/v0.3.0...v0.4.0) - 2026-03-19
- feat(ebs): implement EBS Direct API remaining operations by @sivchari in https://github.com/sivchari/awsim/pull/356

## [v0.3.0](https://github.com/sivchari/awsim/compare/v0.2.0...v0.3.0) - 2026-03-16
- feat(kafka): implement AWS MSK service by @sivchari in https://github.com/sivchari/awsim/pull/305
- feat(rds): add ModifyDBCluster for DocumentDB support by @sivchari in https://github.com/sivchari/awsim/pull/307
- feat(entityresolution): implement AWS Entity Resolution service by @sivchari in https://github.com/sivchari/awsim/pull/308
- feat(memorydb): implement AWS MemoryDB service by @sivchari in https://github.com/sivchari/awsim/pull/309
- feat(glacier): implement AWS Glacier service by @sivchari in https://github.com/sivchari/awsim/pull/310
- feat(elasticbeanstalk): implement AWS Elastic Beanstalk service by @sivchari in https://github.com/sivchari/awsim/pull/311
- feat(ebs): implement AWS EBS direct API service by @sivchari in https://github.com/sivchari/awsim/pull/312
- feat(sts): implement AWS Security Token Service by @sivchari in https://github.com/sivchari/awsim/pull/313
- feat(amplify): implement AWS Amplify service by @sivchari in https://github.com/sivchari/awsim/pull/314
- feat(backup): implement AWS Backup service by @sivchari in https://github.com/sivchari/awsim/pull/315
- feat(dataexchange): implement AWS Data Exchange service by @sivchari in https://github.com/sivchari/awsim/pull/316
- docs: add logo and update service list by @sivchari in https://github.com/sivchari/awsim/pull/317
- feat(codeguru-reviewer): implement AWS CodeGuru Reviewer service by @sivchari in https://github.com/sivchari/awsim/pull/318
- feat(codeguru-profiler): implement AWS CodeGuru Profiler service by @sivchari in https://github.com/sivchari/awsim/pull/319
- release v0.3.0 by @sivchari in https://github.com/sivchari/awsim/pull/320

## [v0.2.0](https://github.com/sivchari/awsim/compare/v0.1.3...v0.2.0) - 2026-03-06
- feat(mq): implement Amazon MQ service by @sivchari in https://github.com/sivchari/awsim/pull/290
- feat(ds): implement AWS Directory Service by @sivchari in https://github.com/sivchari/awsim/pull/292
- refactor: remove unused Prefix() method from Service interface by @sivchari in https://github.com/sivchari/awsim/pull/294
- feat(s3control): implement AWS S3 Control service by @sivchari in https://github.com/sivchari/awsim/pull/295
- feat(route53resolver): implement AWS Route 53 Resolver service by @sivchari in https://github.com/sivchari/awsim/pull/296
- feat(securitylake): implement AWS Security Lake service by @sivchari in https://github.com/sivchari/awsim/pull/297
- feat(finspace): implement AWS FinSpace service by @sivchari in https://github.com/sivchari/awsim/pull/298
- feat(comprehend): implement AWS Comprehend service by @sivchari in https://github.com/sivchari/awsim/pull/299
- feat(resiliencehub): implement AWS Resilience Hub service by @sivchari in https://github.com/sivchari/awsim/pull/300
- feat(ce): implement AWS Cost Explorer service by @sivchari in https://github.com/sivchari/awsim/pull/301
- feat(rekognition): implement AWS Rekognition service by @sivchari in https://github.com/sivchari/awsim/pull/302
- docs: update README with current service list and examples by @sivchari in https://github.com/sivchari/awsim/pull/303
- Release v0.2.0 by @sivchari in https://github.com/sivchari/awsim/pull/304

## [v0.1.3](https://github.com/sivchari/awsim/compare/v0.1.2...v0.1.3) - 2026-02-26
- fix(kinesis): use NextToken parameter in ListStreams by @sivchari in https://github.com/sivchari/awsim/pull/273
- fix(eks): fix nextToken handling and add maxResults validation by @sivchari in https://github.com/sivchari/awsim/pull/274
- fix(globalaccelerator): implement pagination in ListAccelerators by @sivchari in https://github.com/sivchari/awsim/pull/275
- fix(route53): add pagination support to ListHostedZones by @sivchari in https://github.com/sivchari/awsim/pull/276
- fix(appsync): read nextToken and maxResults parameters in ListGraphqlApis by @sivchari in https://github.com/sivchari/awsim/pull/277
- fix(eventbridge): add ManagedBy field to ListEventBuses response by @sivchari in https://github.com/sivchari/awsim/pull/278
- fix(cloudfront): add missing fields to ListDistributions response by @sivchari in https://github.com/sivchari/awsim/pull/279
- fix(organizations): add State field to ListAccounts response by @sivchari in https://github.com/sivchari/awsim/pull/280
- fix(ecs): add maxResults validation to ListClusters by @sivchari in https://github.com/sivchari/awsim/pull/281
- fix(ecr): implement sorting and pagination in ListImages by @sivchari in https://github.com/sivchari/awsim/pull/282
- fix(secretsmanager): add Type field and rotation metadata to ListSecrets response by @sivchari in https://github.com/sivchari/awsim/pull/283
- fix(cognito): populate LambdaConfig in DescribeUserPool response by @sivchari in https://github.com/sivchari/awsim/pull/284
- fix(acm): add missing fields to ListCertificates response by @sivchari in https://github.com/sivchari/awsim/pull/285
- fix(cloudwatch): add OwningAccounts field to ListMetrics response by @sivchari in https://github.com/sivchari/awsim/pull/286
- fix(s3tables): add missing fields and fix pagination by @sivchari in https://github.com/sivchari/awsim/pull/287
- refactor(test): migrate from testify to golden and separate test dependencies by @sivchari in https://github.com/sivchari/awsim/pull/289

## [v0.1.2](https://github.com/sivchari/awsim/compare/v0.1.1...v0.1.2) - 2026-02-26

## [v0.1.1](https://github.com/sivchari/awsim/compare/v0.1.0...v0.1.1) - 2026-02-26
- fix(s3): align ListBuckets response format with AWS API by @sivchari in https://github.com/sivchari/awsim/pull/255

## [v0.1.0](https://github.com/sivchari/awsim/compare/v0.0.2...v0.1.0) - 2026-02-25
- feat(rds): add RDS service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/233
- feat(elasticache): add ElastiCache service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/235
- feat(route53): add Route 53 service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/237
- feat(ec2): add VPC service implementation by @sivchari in https://github.com/sivchari/awsim/pull/238
- feat(elbv2): add ELB v2 service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/239
- feat(cloudformation): add CloudFormation service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/240
- feat(cloudtrail): add CloudTrail service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/241
- feat(configservice): add AWS Config service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/242
- feat(gamelift): add GameLift service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/243
- feat(servicequotas): add Service Quotas service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/244
- feat(organizations): add Organizations service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/245
- feat(forecast): add Forecast service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/246
- feat(pipes): add EventBridge Pipes service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/247
- feat(emrserverless): add EMR Serverless service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/248
- feat(appmesh): add App Mesh service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/249
- chore: bump version to v0.1.0 by @sivchari in https://github.com/sivchari/awsim/pull/250
- feat(scheduler): add EventBridge Scheduler service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/251
- feat(dlm): add DLM service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/252
- feat(sagemaker): add SageMaker service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/253

## [v0.0.2](https://github.com/sivchari/awsim/compare/v0.0.1...v0.0.2) - 2026-02-17
- feat(eks): add basic EKS service implementation by @sivchari in https://github.com/sivchari/awsim/pull/207
- feat(ecs): add basic ECS service implementation by @sivchari in https://github.com/sivchari/awsim/pull/206
- feat(iam): add IAM service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/209
- feat(s3tables): add S3 Tables service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/210
- feat(athena): add Athena service implementation by @sivchari in https://github.com/sivchari/awsim/pull/211
- feat(codeconnections): add CodeConnections service implementation by @sivchari in https://github.com/sivchari/awsim/pull/212
- feat(kms): add KMS service implementation by @sivchari in https://github.com/sivchari/awsim/pull/213
- feat(globalaccelerator): add Global Accelerator service implementation by @sivchari in https://github.com/sivchari/awsim/pull/214
- feat(cognito): add Cognito Identity Provider service implementation by @sivchari in https://github.com/sivchari/awsim/pull/215
- feat(eventbridge): add EventBridge service implementation by @sivchari in https://github.com/sivchari/awsim/pull/216
- feat(kinesis): add basic Kinesis service implementation by @sivchari in https://github.com/sivchari/awsim/pull/217
- feat(sfn): add basic Step Functions service implementation by @sivchari in https://github.com/sivchari/awsim/pull/218
- feat(ecr): add basic ECR service implementation by @sivchari in https://github.com/sivchari/awsim/pull/219
- feat(apigateway): add API Gateway service implementation by @sivchari in https://github.com/sivchari/awsim/pull/220
- feat(sesv2): add basic SES v2 service implementation by @sivchari in https://github.com/sivchari/awsim/pull/221
- feat(acm): add basic ACM service implementation by @sivchari in https://github.com/sivchari/awsim/pull/222
- feat(glue): add basic Glue service implementation by @sivchari in https://github.com/sivchari/awsim/pull/223
- feat(xray): add X-Ray service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/224
- fix(lint): resolve lint issues in ACM and X-Ray services by @sivchari in https://github.com/sivchari/awsim/pull/228
- fix(acm,glue): use JSONProtocolService interface by @sivchari in https://github.com/sivchari/awsim/pull/229
- fix: ACM and Glue JSON protocol service conflict by @sivchari in https://github.com/sivchari/awsim/pull/230
- feat(batch): add Batch service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/226
- feat(cloudfront): add CloudFront service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/231
- feat(cloudwatch): add CloudWatch metrics service implementation by @sivchari in https://github.com/sivchari/awsim/pull/232
- feat(firehose): add Data Firehose service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/227
- feat(appsync): add AppSync service basic implementation by @sivchari in https://github.com/sivchari/awsim/pull/225

## [v0.0.1](https://github.com/sivchari/awsim/commits/v0.0.1) - 2026-02-06
- feat: add project foundation with base interfaces by @sivchari in https://github.com/sivchari/awsim/pull/186
- refactor(service): add auto-registration via init() by @sivchari in https://github.com/sivchari/awsim/pull/187
- feat(s3): add basic S3 service implementation by @sivchari in https://github.com/sivchari/awsim/pull/188
- feat(sqs): add basic SQS service implementation by @sivchari in https://github.com/sivchari/awsim/pull/189
- feat(dynamodb): add basic DynamoDB service implementation by @sivchari in https://github.com/sivchari/awsim/pull/191
- fix(ci): use integration tests for coverage reporting by @sivchari in https://github.com/sivchari/awsim/pull/192
- feat(secretsmanager): add basic Secrets Manager service implementation by @sivchari in https://github.com/sivchari/awsim/pull/193
- feat(sns): add basic SNS service implementation by @sivchari in https://github.com/sivchari/awsim/pull/194
- feat(lambda): add basic Lambda service implementation by @sivchari in https://github.com/sivchari/awsim/pull/195
- feat(lambda): add HTTP proxy support for Lambda invocations by @sivchari in https://github.com/sivchari/awsim/pull/196
- feat(sqs): add FIFO queue support by @sivchari in https://github.com/sivchari/awsim/pull/198
- feat(s3): add presigned URL support by @sivchari in https://github.com/sivchari/awsim/pull/200
- feat(s3): add versioning support by @sivchari in https://github.com/sivchari/awsim/pull/201
- feat(lambda): add EventSourceMapping API support by @sivchari in https://github.com/sivchari/awsim/pull/202
- feat(ssm): add SSM Parameter Store support by @sivchari in https://github.com/sivchari/awsim/pull/203
- feat(s3): add multipart upload support by @sivchari in https://github.com/sivchari/awsim/pull/199
- feat(cloudwatchlogs): add CloudWatch Logs service implementation by @sivchari in https://github.com/sivchari/awsim/pull/204
- feat(ec2): implement EC2 service with basic instance operations by @sivchari in https://github.com/sivchari/awsim/pull/205
