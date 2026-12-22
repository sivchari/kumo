//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

// unknownInstanceID is a well formed ID that names no instance.
const unknownInstanceID = "i-00000000000000000"

// stateChangeIgnore are the dynamic fields of a state change response.
var stateChangeIgnore = golden.WithIgnoreFields("InstanceId", "ResultMetadata")

// asEC2APIErrorFor returns the API error with the instance ID in its message
// replaced, so that the golden file covers the rest of the message.
func asEC2APIErrorFor(t *testing.T, err error, instanceID string) ec2APIError {
	t.Helper()

	apiErr := asEC2APIError(t, err)
	apiErr.Message = strings.ReplaceAll(apiErr.Message, instanceID, "INSTANCE_ID")

	return apiErr
}

func stopTestInstance(t *testing.T, client *ec2.Client, id string) {
	t.Helper()

	if _, err := client.StopInstances(t.Context(), &ec2.StopInstancesInput{InstanceIds: []string{id}}); err != nil {
		t.Fatal(err)
	}
}

func terminateTestInstance(t *testing.T, client *ec2.Client, id string) {
	t.Helper()

	if _, err := client.TerminateInstances(t.Context(), &ec2.TerminateInstancesInput{InstanceIds: []string{id}}); err != nil {
		t.Fatal(err)
	}
}

func assertInstanceState(t *testing.T, client *ec2.Client, id string, want types.InstanceStateName) {
	t.Helper()

	if got := describeTestInstance(t, client, id).State.Name; got != want {
		t.Errorf("state of %s = %s, want %s", id, got, want)
	}
}

// A launch answers with a pending instance, which reads as running at once, so
// that the SDK waiter returns.
func TestEC2_InstanceState_Launch(t *testing.T) {
	client := newEC2Client(t)

	out := runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId:      aws.String("ami-12345678"),
		InstanceType: types.InstanceTypeT2Micro,
	})
	golden.New(t).Assert(t.Name()+"_run", out.Instances[0].State)

	id := aws.ToString(out.Instances[0].InstanceId)
	assertInstanceState(t, client, id, types.InstanceStateNameRunning)

	if err := ec2.NewInstanceRunningWaiter(client).Wait(t.Context(),
		&ec2.DescribeInstancesInput{InstanceIds: []string{id}}, time.Minute); err != nil {
		t.Errorf("waiting for the instance to run: %v", err)
	}
}

// A request for the state an instance is already in succeeds and changes
// nothing.
func TestEC2_InstanceState_NoOp(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	id := runTestInstance(t, client)
	ids := []string{id}

	started, err := client.StartInstances(ctx, &ec2.StartInstancesInput{InstanceIds: ids})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, stateChangeIgnore).Assert(t.Name()+"_start_running", started)
	assertInstanceState(t, client, id, types.InstanceStateNameRunning)

	stopTestInstance(t, client, id)

	stopped, err := client.StopInstances(ctx, &ec2.StopInstancesInput{InstanceIds: ids})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, stateChangeIgnore).Assert(t.Name()+"_stop_stopped", stopped)
	assertInstanceState(t, client, id, types.InstanceStateNameStopped)

	terminated, err := client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: ids})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, stateChangeIgnore).Assert(t.Name()+"_terminate_stopped", terminated)

	again, err := client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: ids})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, stateChangeIgnore).Assert(t.Name()+"_terminate_terminated", again)
	assertInstanceState(t, client, id, types.InstanceStateNameTerminated)
}

// A terminated instance cannot be stopped or started again.
func TestEC2_InstanceState_Terminated(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	id := runTestInstance(t, client)
	terminateTestInstance(t, client, id)

	_, err := client.StopInstances(ctx, &ec2.StopInstancesInput{InstanceIds: []string{id}})
	golden.New(t).Assert(t.Name()+"_stop", asEC2APIErrorFor(t, err, id))
	assertInstanceState(t, client, id, types.InstanceStateNameTerminated)

	_, err = client.StartInstances(ctx, &ec2.StartInstancesInput{InstanceIds: []string{id}})
	golden.New(t).Assert(t.Name()+"_start", asEC2APIErrorFor(t, err, id))
	assertInstanceState(t, client, id, types.InstanceStateNameTerminated)
}

// A request with one instance that cannot take it changes none of the others.
func TestEC2_InstanceState_AllOrNothing(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	running := runTestInstance(t, client)
	stopped := runTestInstance(t, client)
	terminated := runTestInstance(t, client)

	stopTestInstance(t, client, stopped)
	terminateTestInstance(t, client, terminated)

	_, err := client.StopInstances(ctx, &ec2.StopInstancesInput{InstanceIds: []string{running, terminated}})
	golden.New(t).Assert(t.Name()+"_stop_terminated", asEC2APIErrorFor(t, err, terminated))

	_, err = client.StartInstances(ctx, &ec2.StartInstancesInput{InstanceIds: []string{stopped, terminated}})
	golden.New(t).Assert(t.Name()+"_start_terminated", asEC2APIErrorFor(t, err, terminated))

	_, err = client.StopInstances(ctx, &ec2.StopInstancesInput{InstanceIds: []string{running, unknownInstanceID}})
	golden.New(t).Assert(t.Name()+"_stop_unknown", asEC2APIError(t, err))

	_, err = client.StartInstances(ctx, &ec2.StartInstancesInput{InstanceIds: []string{stopped, unknownInstanceID}})
	golden.New(t).Assert(t.Name()+"_start_unknown", asEC2APIError(t, err))

	_, err = client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{running, unknownInstanceID}})
	golden.New(t).Assert(t.Name()+"_terminate_unknown", asEC2APIError(t, err))

	assertInstanceState(t, client, running, types.InstanceStateNameRunning)
	assertInstanceState(t, client, stopped, types.InstanceStateNameStopped)
}

// A malformed ID is reported as such rather than as a missing instance, and
// changes none of the other instances of the request.
func TestEC2_InstanceState_MalformedID(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	running := runTestInstance(t, client)
	stopped := runTestInstance(t, client)
	stopTestInstance(t, client, stopped)

	_, err := client.StopInstances(ctx, &ec2.StopInstancesInput{InstanceIds: []string{running, "i-nope"}})
	golden.New(t).Assert(t.Name()+"_stop", asEC2APIError(t, err))

	_, err = client.StartInstances(ctx, &ec2.StartInstancesInput{InstanceIds: []string{stopped, "i-nope"}})
	golden.New(t).Assert(t.Name()+"_start", asEC2APIError(t, err))

	_, err = client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{running, "i-nope"}})
	golden.New(t).Assert(t.Name()+"_terminate", asEC2APIError(t, err))

	_, err = client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{unknownInstanceID, "i-nope"}})
	golden.New(t).Assert(t.Name()+"_after_unknown", asEC2APIError(t, err))

	assertInstanceState(t, client, running, types.InstanceStateNameRunning)
	assertInstanceState(t, client, stopped, types.InstanceStateNameStopped)
}

func runTestInstanceInZone(t *testing.T, client *ec2.Client, zone string) string {
	t.Helper()

	out, err := client.RunInstances(t.Context(), &ec2.RunInstancesInput{
		ImageId:      aws.String("ami-12345678"),
		InstanceType: types.InstanceTypeT2Micro,
		MinCount:     aws.Int32(1),
		MaxCount:     aws.Int32(1),
		Placement:    &types.Placement{AvailabilityZone: aws.String(zone)},
	})
	if err != nil {
		t.Fatalf("failed to run instance: %v", err)
	}

	id := *out.Instances[0].InstanceId

	t.Cleanup(func() { terminateProtectedInstance(client, id) })

	return id
}

// terminateProtectedInstance lifts both protections, which one request cannot
// do, and terminates the instance, ignoring errors as cleanup does.
func terminateProtectedInstance(client *ec2.Client, id string) {
	ctx := context.Background()

	_, _ = client.ModifyInstanceAttribute(ctx, &ec2.ModifyInstanceAttributeInput{
		InstanceId:            aws.String(id),
		DisableApiTermination: &types.AttributeBooleanValue{Value: aws.Bool(false)},
	})
	_, _ = client.ModifyInstanceAttribute(ctx, &ec2.ModifyInstanceAttributeInput{
		InstanceId:     aws.String(id),
		DisableApiStop: &types.AttributeBooleanValue{Value: aws.Bool(false)},
	})
	_, _ = client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{id}})
}

// Stop protection also refuses termination, and spares the instances in the
// zone of the protected one as termination protection does.
func TestEC2_TerminateInstances_StopProtection(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	otherZone := runTestInstanceInZone(t, client, "us-east-1a")
	protected := runTestInstanceInZone(t, client, "us-east-1b")
	sameZone := runTestInstanceInZone(t, client, "us-east-1b")

	modify := func(input *ec2.ModifyInstanceAttributeInput) {
		t.Helper()

		input.InstanceId = aws.String(protected)

		if _, err := client.ModifyInstanceAttribute(ctx, input); err != nil {
			t.Fatal(err)
		}
	}

	modify(&ec2.ModifyInstanceAttributeInput{DisableApiStop: &types.AttributeBooleanValue{Value: aws.Bool(true)}})

	_, err := client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{
		InstanceIds: []string{otherZone, sameZone, protected},
	})
	golden.New(t).Assert(t.Name()+"_stop_protected", asEC2APIErrorFor(t, err, protected))

	assertInstanceState(t, client, otherZone, types.InstanceStateNameTerminated)
	assertInstanceState(t, client, sameZone, types.InstanceStateNameRunning)
	assertInstanceState(t, client, protected, types.InstanceStateNameRunning)

	modify(&ec2.ModifyInstanceAttributeInput{DisableApiTermination: &types.AttributeBooleanValue{Value: aws.Bool(true)}})

	_, err = client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{protected}})
	golden.New(t).Assert(t.Name()+"_both_protected", asEC2APIErrorFor(t, err, protected))

	modify(&ec2.ModifyInstanceAttributeInput{DisableApiTermination: &types.AttributeBooleanValue{Value: aws.Bool(false)}})
	modify(&ec2.ModifyInstanceAttributeInput{DisableApiStop: &types.AttributeBooleanValue{Value: aws.Bool(false)}})

	terminated, err := client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{protected}})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, stateChangeIgnore).Assert(t.Name()+"_lifted", terminated)
}

// Termination protection fails the request and spares the instances in the
// zone of the protected one, while those in other zones are terminated.
func TestEC2_TerminateInstances_ProtectionByZone(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	otherZone := runTestInstanceInZone(t, client, "us-east-1a")
	protected := runTestInstanceInZone(t, client, "us-east-1b")
	sameZone := runTestInstanceInZone(t, client, "us-east-1b")

	if _, err := client.ModifyInstanceAttribute(ctx, &ec2.ModifyInstanceAttributeInput{
		InstanceId:            aws.String(protected),
		DisableApiTermination: &types.AttributeBooleanValue{Value: aws.Bool(true)},
	}); err != nil {
		t.Fatal(err)
	}

	_, err := client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{
		InstanceIds: []string{otherZone, sameZone, protected},
	})
	golden.New(t).Assert(t.Name(), asEC2APIErrorFor(t, err, protected))

	assertInstanceState(t, client, otherZone, types.InstanceStateNameTerminated)
	assertInstanceState(t, client, sameZone, types.InstanceStateNameRunning)
	assertInstanceState(t, client, protected, types.InstanceStateNameRunning)
}
