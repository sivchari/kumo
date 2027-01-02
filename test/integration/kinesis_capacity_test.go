//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kinesis"
	"github.com/aws/aws-sdk-go-v2/service/kinesis/types"
	"github.com/sivchari/golden"
)

// kinesisCapacity is the settings that decide what a stream can take.
type kinesisCapacity struct {
	Mode       types.StreamMode
	OpenShards int32
	MaxRecord  int32
	Warm       int32
}

func describeKinesisCapacity(t *testing.T, client *kinesis.Client, name string) kinesisCapacity {
	t.Helper()

	out, err := client.DescribeStreamSummary(t.Context(), &kinesis.DescribeStreamSummaryInput{StreamName: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	summary := out.StreamDescriptionSummary
	capacity := kinesisCapacity{
		Mode:       summary.StreamModeDetails.StreamMode,
		OpenShards: aws.ToInt32(summary.OpenShardCount),
		MaxRecord:  aws.ToInt32(summary.MaxRecordSizeInKiB),
	}

	if summary.WarmThroughput != nil {
		capacity.Warm = aws.ToInt32(summary.WarmThroughput.CurrentMiBps)
	}

	return capacity
}

func kinesisARN(t *testing.T, client *kinesis.Client, name string) *string {
	t.Helper()

	out, err := client.DescribeStreamSummary(t.Context(), &kinesis.DescribeStreamSummaryInput{StreamName: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	return out.StreamDescriptionSummary.StreamARN
}

// The shards and the capacity mode of the account's streams are counted, which
// Terraform reads when it plans a stream.
func TestKinesis_DescribeLimits(t *testing.T) {
	client := newKinesisClient(t)

	limits := func() *kinesis.DescribeLimitsOutput {
		out, err := client.DescribeLimits(t.Context(), &kinesis.DescribeLimitsInput{})
		if err != nil {
			t.Fatalf("DescribeLimits: %v", err)
		}

		return out
	}

	before := limits()

	createKinesisStream(t, client, "test-limits-provisioned-stream", 3)

	_, err := client.CreateStream(t.Context(), &kinesis.CreateStreamInput{StreamName: aws.String("test-limits-on-demand-stream")})
	if err != nil {
		t.Fatal(err)
	}

	deleteStreamOnCleanup(t, client, "test-limits-on-demand-stream")

	after := limits()

	if got := aws.ToInt32(after.OpenShardCount) - aws.ToInt32(before.OpenShardCount); got != 7 {
		t.Errorf("OpenShardCount grew by %d, want 7", got)
	}

	if got := aws.ToInt32(after.OnDemandStreamCount) - aws.ToInt32(before.OnDemandStreamCount); got != 1 {
		t.Errorf("OnDemandStreamCount grew by %d, want 1", got)
	}

	if aws.ToInt32(after.ShardLimit) < aws.ToInt32(after.OpenShardCount) || aws.ToInt32(after.OnDemandStreamCountLimit) < 1 {
		t.Errorf("limits are %d shards and %d on-demand streams", aws.ToInt32(after.ShardLimit), aws.ToInt32(after.OnDemandStreamCountLimit))
	}
}

// A stream can change its capacity mode and keeps its records, and its shards
// can be changed in provisioned mode only.
func TestKinesis_UpdateStreamMode(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	name := "test-stream-mode-stream"
	createKinesisStream(t, client, name, 2)
	arn := kinesisARN(t, client, name)

	update := func(mode types.StreamMode, warm *int32) error {
		_, err := client.UpdateStreamMode(ctx, &kinesis.UpdateStreamModeInput{
			StreamARN:           arn,
			StreamModeDetails:   &types.StreamModeDetails{StreamMode: mode},
			WarmThroughputMiBps: warm,
		})

		return err
	}

	putKinesisAt(t, client, name, "kept", "0")
	expectKinesisError(t, "UpdateStreamMode with a warm throughput to provisioned",
		update(types.StreamModeProvisioned, aws.Int32(10)), "InvalidArgumentException")

	if err := update(types.StreamModeOnDemand, nil); err != nil {
		t.Fatalf("UpdateStreamMode: %v", err)
	}

	onDemand := describeKinesisCapacity(t, client, name)

	_, err := client.UpdateShardCount(ctx, &kinesis.UpdateShardCountInput{
		StreamARN: arn, TargetShardCount: aws.Int32(4), ScalingType: types.ScalingTypeUniformScaling,
	})
	expectKinesisError(t, "UpdateShardCount of an on-demand stream", err, "ValidationException")

	if err := update(types.StreamModeProvisioned, nil); err != nil {
		t.Fatalf("UpdateStreamMode: %v", err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"onDemand":    onDemand,
		"provisioned": describeKinesisCapacity(t, client, name),
		"records":     kinesisData(readShard(t, client, name, aws.String("shardId-000000000000"))),
	})
}

// A stream takes records up to the size it was last set to.
func TestKinesis_UpdateMaxRecordSize(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	name := "test-record-size-stream"
	createKinesisStream(t, client, name, 1)
	arn := kinesisARN(t, client, name)

	put := func() error {
		_, err := client.PutRecord(ctx, &kinesis.PutRecordInput{
			StreamName: aws.String(name), Data: make([]byte, 2<<20), PartitionKey: aws.String("key"),
		})

		return err
	}
	update := func(size int32) error {
		_, err := client.UpdateMaxRecordSize(ctx, &kinesis.UpdateMaxRecordSizeInput{
			StreamARN: arn, MaxRecordSizeInKiB: aws.Int32(size),
		})

		return err
	}

	expectKinesisError(t, "PutRecord of 2 MiB", put(), "ValidationException")
	expectKinesisError(t, "UpdateMaxRecordSize to over 10 MiB", update(10241), "ValidationException")

	if err := update(2048); err != nil {
		t.Fatalf("UpdateMaxRecordSize: %v", err)
	}

	if err := put(); err != nil {
		t.Errorf("PutRecord of 2 MiB after the update: %v", err)
	}

	if size := describeKinesisCapacity(t, client, name).MaxRecord; size != 2048 {
		t.Errorf("MaxRecordSizeInKiB is %d, want 2048", size)
	}
}

// An account that committed to a throughput can warm its on-demand streams. A
// commitment lasts a day at least.
func TestKinesis_WarmThroughput(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()

	commit := func(status types.MinimumThroughputBillingCommitmentInputStatus) types.MinimumThroughputBillingCommitmentOutputStatus {
		out, err := client.UpdateAccountSettings(ctx, &kinesis.UpdateAccountSettingsInput{
			MinimumThroughputBillingCommitment: &types.MinimumThroughputBillingCommitmentInput{Status: status},
		})
		if err != nil {
			t.Fatalf("UpdateAccountSettings %s: %v", status, err)
		}

		described, err := client.DescribeAccountSettings(ctx, &kinesis.DescribeAccountSettingsInput{})
		if err != nil {
			t.Fatalf("DescribeAccountSettings: %v", err)
		}

		got := out.MinimumThroughputBillingCommitment
		if got.StartedAt == nil || described.MinimumThroughputBillingCommitment.Status != got.Status {
			t.Errorf("commitment is %+v, then %+v", got, described.MinimumThroughputBillingCommitment)
		}

		return got.Status
	}

	statuses := []types.MinimumThroughputBillingCommitmentOutputStatus{
		commit(types.MinimumThroughputBillingCommitmentInputStatusEnabled),
		commit(types.MinimumThroughputBillingCommitmentInputStatusDisabled),
		commit(types.MinimumThroughputBillingCommitmentInputStatusEnabled),
	}

	name := "test-warm-stream"

	_, err := client.CreateStream(ctx, &kinesis.CreateStreamInput{StreamName: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	deleteStreamOnCleanup(t, client, name)

	out, err := client.UpdateStreamWarmThroughput(ctx, &kinesis.UpdateStreamWarmThroughputInput{
		StreamName: aws.String(name), WarmThroughputMiBps: aws.Int32(100),
	})
	if err != nil {
		t.Fatalf("UpdateStreamWarmThroughput: %v", err)
	}

	createKinesisStream(t, client, "test-warm-provisioned-stream", 1)

	_, err = client.UpdateStreamWarmThroughput(ctx, &kinesis.UpdateStreamWarmThroughputInput{
		StreamName: aws.String("test-warm-provisioned-stream"), WarmThroughputMiBps: aws.Int32(100),
	})
	expectKinesisError(t, "UpdateStreamWarmThroughput of a provisioned stream", err, "ValidationException")

	golden.New(t).Assert(t.Name(), map[string]any{
		"statuses": statuses,
		"target":   aws.ToInt32(out.WarmThroughput.TargetMiBps),
		"stream":   describeKinesisCapacity(t, client, name),
	})
}

// Enhanced monitoring reports the metrics before and after a change, and ALL
// stands for every one of them.
func TestKinesis_EnhancedMonitoring(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	name := "test-monitoring-stream"
	createKinesisStream(t, client, name, 1)

	enabled, err := client.EnableEnhancedMonitoring(ctx, &kinesis.EnableEnhancedMonitoringInput{
		StreamName:        aws.String(name),
		ShardLevelMetrics: []types.MetricsName{types.MetricsNameOutgoingBytes, types.MetricsNameIncomingBytes},
	})
	if err != nil {
		t.Fatalf("EnableEnhancedMonitoring: %v", err)
	}

	all, err := client.EnableEnhancedMonitoring(ctx, &kinesis.EnableEnhancedMonitoringInput{
		StreamName: aws.String(name), ShardLevelMetrics: []types.MetricsName{types.MetricsNameAll},
	})
	if err != nil {
		t.Fatalf("EnableEnhancedMonitoring: %v", err)
	}

	disabled, err := client.DisableEnhancedMonitoring(ctx, &kinesis.DisableEnhancedMonitoringInput{
		StreamName: aws.String(name), ShardLevelMetrics: []types.MetricsName{types.MetricsNameIncomingBytes},
	})
	if err != nil {
		t.Fatalf("DisableEnhancedMonitoring: %v", err)
	}

	_, err = client.EnableEnhancedMonitoring(ctx, &kinesis.EnableEnhancedMonitoringInput{
		StreamName: aws.String(name), ShardLevelMetrics: []types.MetricsName{"Nonsense"},
	})
	expectKinesisError(t, "EnableEnhancedMonitoring of no metric", err, "ValidationException")

	summary, err := client.DescribeStreamSummary(ctx, &kinesis.DescribeStreamSummaryInput{StreamName: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"enabled":  [][]types.MetricsName{enabled.CurrentShardLevelMetrics, enabled.DesiredShardLevelMetrics},
		"all":      all.DesiredShardLevelMetrics,
		"disabled": disabled.DesiredShardLevelMetrics,
		"summary":  summary.StreamDescriptionSummary.EnhancedMonitoring[0].ShardLevelMetrics,
	})
}
