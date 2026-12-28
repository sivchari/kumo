{
  "0 tag": "owner=neptune",
  "1 while a Neptune cluster uses it": "InvalidDBSubnetGroupStateFault: Cannot delete the subnet group 'test-shared-subnet-group' because at least one DB cluster: test-shared-group-cluster is still using it.",
  "2 after the Neptune cluster": "ok",
  "3 while a DocumentDB cluster uses it": "InvalidDBSubnetGroupStateFault: Cannot delete the subnet group 'test-shared-subnet-group' because at least one DB cluster: test-shared-group-cluster is still using it.",
  "4 after the DocumentDB cluster": "ok",
  "5 while a Neptune instance uses it": "InvalidDBSubnetGroupStateFault: Cannot delete the subnet group 'test-shared-subnet-group' because at least one DB instance: test-shared-group-instance is still using it.",
  "6 after the Neptune instance": "ok"
}