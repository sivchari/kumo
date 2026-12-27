package documentdb

import (
	"encoding/json"
	"testing"
)

// A rename that differs in case only changes the spelling of what an earlier
// version saved.
func TestMemoryStorage_Modify_RenamesInCaseOnly(t *testing.T) {
	t.Parallel()

	const (
		saved = `{"instances": {"Twin": {"DBInstanceIdentifier": "Twin"}},
			"clusters": {"Twin": {"DBClusterIdentifier": "Twin"}}}`
		lower = "twin"
	)

	ctx, storage := t.Context(), NewMemoryStorage()
	if err := json.Unmarshal([]byte(saved), storage); err != nil {
		t.Fatal(err)
	}

	instance, err := storage.ModifyDBInstance(ctx, &ModifyDBInstanceInput{DBInstanceIdentifier: lower, NewDBInstanceIdentifier: lower})
	if err != nil || instance.DBInstanceIdentifier != lower || instance.DBInstanceArn != "arn:aws:rds:us-east-1:000000000000:db:twin" {
		t.Errorf("ModifyDBInstance = %+v, %v", instance, err)
	}

	cluster, err := storage.ModifyDBCluster(ctx, &ModifyDBClusterInput{DBClusterIdentifier: lower, NewDBClusterIdentifier: "TWIN"})
	if err != nil || cluster.DBClusterIdentifier != lower || cluster.DBClusterArn != "arn:aws:rds:us-east-1:000000000000:cluster:twin" {
		t.Errorf("ModifyDBCluster = %+v, %v", cluster, err)
	}
}
