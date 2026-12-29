//go:build integration

package integration

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	snstypes "github.com/aws/aws-sdk-go-v2/service/sns/types"
	"github.com/sivchari/golden"
)

const (
	// pushCredential is the secret the tests register; it must never be read back.
	pushCredential = "push-secret-api-key"

	snsPlatformGCM = "GCM"
	snsAttrEnabled = "Enabled"
)

// createSNSTestPlatformApplication creates a platform application that is
// deleted when the test ends.
func createSNSTestPlatformApplication(t *testing.T, client *sns.Client, name, platform string, attrs map[string]string) *string {
	t.Helper()

	out, err := client.CreatePlatformApplication(t.Context(), &sns.CreatePlatformApplicationInput{
		Name:       aws.String(name),
		Platform:   aws.String(platform),
		Attributes: attrs,
	})
	if err != nil {
		t.Fatalf("CreatePlatformApplication(%s): %v", name, err)
	}

	t.Cleanup(func() {
		_, _ = client.DeletePlatformApplication(context.Background(), &sns.DeletePlatformApplicationInput{
			PlatformApplicationArn: out.PlatformApplicationArn,
		})
	})

	return out.PlatformApplicationArn
}

func TestSNS_PlatformApplicationLifecycle(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	createOutput, err := client.CreatePlatformApplication(ctx, &sns.CreatePlatformApplicationInput{
		Name:     aws.String("test-platform-app-lifecycle"),
		Platform: aws.String(snsPlatformGCM),
		Attributes: map[string]string{
			"PlatformCredential": pushCredential,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	arn := createOutput.PlatformApplicationArn

	t.Cleanup(func() {
		_, _ = client.DeletePlatformApplication(context.Background(), &sns.DeletePlatformApplicationInput{PlatformApplicationArn: arn})
	})

	golden.New(t, golden.WithIgnoreFields("PlatformApplicationArn", "ResultMetadata")).Assert(t.Name()+"_create", createOutput)

	if want := "arn:aws:sns:us-east-1:000000000000:app/GCM/test-platform-app-lifecycle"; aws.ToString(arn) != want {
		t.Errorf("PlatformApplicationArn = %q, want %q", aws.ToString(arn), want)
	}

	// The credential is accepted but never read back.
	got, err := client.GetPlatformApplicationAttributes(ctx, &sns.GetPlatformApplicationAttributesInput{PlatformApplicationArn: arn})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_get_initial", got)

	if _, err := client.SetPlatformApplicationAttributes(ctx, &sns.SetPlatformApplicationAttributesInput{
		PlatformApplicationArn: arn,
		Attributes: map[string]string{
			"EventDeliveryFailure":      "arn:aws:sns:us-east-1:000000000000:push-failures",
			"SuccessFeedbackSampleRate": "10",
			"PlatformCredential":        "rotated-" + pushCredential,
		},
	}); err != nil {
		t.Fatal(err)
	}

	got, err = client.GetPlatformApplicationAttributes(ctx, &sns.GetPlatformApplicationAttributesInput{PlatformApplicationArn: arn})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_get_updated", got)

	// Setting one attribute keeps the others.
	if _, err := client.SetPlatformApplicationAttributes(ctx, &sns.SetPlatformApplicationAttributesInput{
		PlatformApplicationArn: arn,
		Attributes:             map[string]string{"SuccessFeedbackSampleRate": "20"},
	}); err != nil {
		t.Fatal(err)
	}

	got, err = client.GetPlatformApplicationAttributes(ctx, &sns.GetPlatformApplicationAttributesInput{PlatformApplicationArn: arn})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_get_merged", got)

	listed, err := client.ListPlatformApplications(ctx, &sns.ListPlatformApplicationsInput{})
	if err != nil {
		t.Fatal(err)
	}

	found := false

	for _, application := range listed.PlatformApplications {
		if aws.ToString(application.PlatformApplicationArn) != aws.ToString(arn) {
			continue
		}

		found = true

		golden.New(t).Assert(t.Name()+"_list_member", application.Attributes)
	}

	if !found {
		t.Errorf("platform application %s not found in list", aws.ToString(arn))
	}

	if _, err := client.DeletePlatformApplication(ctx, &sns.DeletePlatformApplicationInput{PlatformApplicationArn: arn}); err != nil {
		t.Fatal(err)
	}

	// Deleting again succeeds, as in SNS.
	if _, err := client.DeletePlatformApplication(ctx, &sns.DeletePlatformApplicationInput{PlatformApplicationArn: arn}); err != nil {
		t.Fatalf("second DeletePlatformApplication: %v", err)
	}

	_, err = client.GetPlatformApplicationAttributes(ctx, &sns.GetPlatformApplicationAttributesInput{PlatformApplicationArn: arn})
	if err == nil {
		t.Fatal("expected NotFound for a deleted platform application")
	}

	golden.New(t).Assert(t.Name()+"_get_deleted", snsErrorOf(t, err))
}

func TestSNS_PlatformApplicationRefusals(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	create := func(name, platform string, attrs map[string]string) *sns.CreatePlatformApplicationInput {
		return &sns.CreatePlatformApplicationInput{Name: aws.String(name), Platform: aws.String(platform), Attributes: attrs}
	}

	tests := map[string]*sns.CreatePlatformApplicationInput{
		"unknown_platform":       create("test-platform-app-refused", "SMOKE_SIGNAL", map[string]string{"PlatformCredential": pushCredential}),
		"missing_credential":     create("test-platform-app-refused", snsPlatformGCM, map[string]string{}),
		"apns_missing_principal": create("test-platform-app-refused", "APNS", map[string]string{"PlatformCredential": pushCredential}),
		"adm_missing_principal":  create("test-platform-app-refused", "ADM", map[string]string{"PlatformCredential": pushCredential}),
		"name_with_space":        create("bad name", snsPlatformGCM, map[string]string{"PlatformCredential": pushCredential}),
		"unknown_attribute":      create("test-platform-app-refused", snsPlatformGCM, map[string]string{"PlatformCredential": pushCredential, "Colour": "red"}),
		"sample_rate_too_high":   create("test-platform-app-refused", snsPlatformGCM, map[string]string{"PlatformCredential": pushCredential, "SuccessFeedbackSampleRate": "101"}),
		"apple_key_on_gcm":       create("test-platform-app-refused", snsPlatformGCM, map[string]string{"PlatformCredential": pushCredential, "ApplePlatformTeamID": "TEAM"}),
	}

	got := make(map[string]snsError, len(tests))

	for name, in := range tests {
		_, err := client.CreatePlatformApplication(ctx, in)
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		got[name] = snsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name()+"_create", got)

	arn := createSNSTestPlatformApplication(t, client, "test-platform-app-set-refused", snsPlatformGCM, map[string]string{"PlatformCredential": pushCredential})

	setRefusals := map[string]*sns.SetPlatformApplicationAttributesInput{
		"no_attributes":     {PlatformApplicationArn: arn, Attributes: map[string]string{}},
		"unknown_attribute": {PlatformApplicationArn: arn, Attributes: map[string]string{"Colour": "red"}},
		"empty_credential":  {PlatformApplicationArn: arn, Attributes: map[string]string{"PlatformCredential": ""}},
		"sample_rate_text":  {PlatformApplicationArn: arn, Attributes: map[string]string{"SuccessFeedbackSampleRate": "often"}},
		"unknown_application": {
			PlatformApplicationArn: aws.String("arn:aws:sns:us-east-1:000000000000:app/GCM/test-platform-app-missing"),
			Attributes:             map[string]string{"SuccessFeedbackSampleRate": "10"},
		},
		"not_an_application_arn": {PlatformApplicationArn: aws.String("arn:aws:sns:us-east-1:000000000000:a-topic"), Attributes: map[string]string{"SuccessFeedbackSampleRate": "10"}},
	}

	gotSet := make(map[string]snsError, len(setRefusals))

	for name, in := range setRefusals {
		_, err := client.SetPlatformApplicationAttributes(ctx, in)
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		gotSet[name] = snsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name()+"_set", gotSet)
}

func TestSNS_PlatformApplicationCreateIdempotent(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	attrs := map[string]string{"PlatformCredential": pushCredential}

	first := createSNSTestPlatformApplication(t, client, "test-platform-app-idempotent", snsPlatformGCM, attrs)

	again, err := client.CreatePlatformApplication(ctx, &sns.CreatePlatformApplicationInput{
		Name: aws.String("test-platform-app-idempotent"), Platform: aws.String(snsPlatformGCM), Attributes: attrs,
	})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(again.PlatformApplicationArn) != aws.ToString(first) {
		t.Errorf("same name and attributes returned %s, want %s", aws.ToString(again.PlatformApplicationArn), aws.ToString(first))
	}

	_, err = client.CreatePlatformApplication(ctx, &sns.CreatePlatformApplicationInput{
		Name: aws.String("test-platform-app-idempotent"), Platform: aws.String(snsPlatformGCM),
		Attributes: map[string]string{"PlatformCredential": "another-" + pushCredential},
	})
	if err == nil {
		t.Fatal("expected a refusal for the same name with different attributes")
	}

	golden.New(t).Assert(t.Name()+"_different_attributes", snsErrorOf(t, err))
}

func TestSNS_PlatformEndpointLifecycle(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	appARN := createSNSTestPlatformApplication(t, client, "test-platform-endpoint-lifecycle", snsPlatformGCM, map[string]string{"PlatformCredential": pushCredential})

	createOutput, err := client.CreatePlatformEndpoint(ctx, &sns.CreatePlatformEndpointInput{
		PlatformApplicationArn: appARN,
		Token:                  aws.String("device-token-1"),
		CustomUserData:         aws.String("user-1"),
	})
	if err != nil {
		t.Fatal(err)
	}

	endpointARN := createOutput.EndpointArn

	golden.New(t, golden.WithIgnoreFields("EndpointArn", "ResultMetadata")).Assert(t.Name()+"_create", createOutput)

	wantPrefix := "arn:aws:sns:us-east-1:000000000000:endpoint/GCM/test-platform-endpoint-lifecycle/"
	if got := aws.ToString(endpointARN); len(got) <= len(wantPrefix) || got[:len(wantPrefix)] != wantPrefix {
		t.Errorf("EndpointArn = %q, want prefix %q", got, wantPrefix)
	}

	// The same token with the same attributes is the same endpoint.
	again, err := client.CreatePlatformEndpoint(ctx, &sns.CreatePlatformEndpointInput{
		PlatformApplicationArn: appARN,
		Token:                  aws.String("device-token-1"),
		CustomUserData:         aws.String("user-1"),
	})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(again.EndpointArn) != aws.ToString(endpointARN) {
		t.Errorf("idempotent create returned %s, want %s", aws.ToString(again.EndpointArn), aws.ToString(endpointARN))
	}

	// A token is one endpoint of an application, not of all of them.
	otherApp := createSNSTestPlatformApplication(t, client, "test-platform-endpoint-other", snsPlatformGCM, map[string]string{"PlatformCredential": pushCredential})

	other, err := client.CreatePlatformEndpoint(ctx, &sns.CreatePlatformEndpointInput{
		PlatformApplicationArn: otherApp,
		Token:                  aws.String("device-token-1"),
		CustomUserData:         aws.String("user-2"),
	})
	if err != nil {
		t.Fatalf("the same token in another application: %v", err)
	}

	if aws.ToString(other.EndpointArn) == aws.ToString(endpointARN) {
		t.Errorf("another application got the endpoint %s", aws.ToString(endpointARN))
	}

	// The same token with other attributes is refused, naming the endpoint.
	_, err = client.CreatePlatformEndpoint(ctx, &sns.CreatePlatformEndpointInput{
		PlatformApplicationArn: appARN,
		Token:                  aws.String("device-token-1"),
		CustomUserData:         aws.String("user-2"),
	})
	if err == nil {
		t.Fatal("expected a refusal for the same token with different attributes")
	}

	refusal := snsErrorOf(t, err)
	if want := fmt.Sprintf("Invalid parameter: Token Reason: Endpoint %s already exists with the same Token, but different attributes.", aws.ToString(endpointARN)); refusal.Message != want {
		t.Errorf("refusal message = %q, want %q", refusal.Message, want)
	}

	got, err := client.GetEndpointAttributes(ctx, &sns.GetEndpointAttributesInput{EndpointArn: endpointARN})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_get_initial", got)

	if _, err := client.SetEndpointAttributes(ctx, &sns.SetEndpointAttributesInput{
		EndpointArn: endpointARN,
		Attributes:  map[string]string{snsAttrEnabled: "false", "Token": "device-token-1b"},
	}); err != nil {
		t.Fatal(err)
	}

	got, err = client.GetEndpointAttributes(ctx, &sns.GetEndpointAttributesInput{EndpointArn: endpointARN})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_get_updated", got)

	listed, err := client.ListEndpointsByPlatformApplication(ctx, &sns.ListEndpointsByPlatformApplicationInput{PlatformApplicationArn: appARN})
	if err != nil {
		t.Fatal(err)
	}

	if len(listed.Endpoints) != 1 || aws.ToString(listed.Endpoints[0].EndpointArn) != aws.ToString(endpointARN) {
		t.Fatalf("ListEndpointsByPlatformApplication = %+v, want just %s", listed.Endpoints, aws.ToString(endpointARN))
	}

	golden.New(t).Assert(t.Name()+"_list_member", listed.Endpoints[0].Attributes)

	if _, err := client.DeleteEndpoint(ctx, &sns.DeleteEndpointInput{EndpointArn: endpointARN}); err != nil {
		t.Fatal(err)
	}

	// Deleting again succeeds, as in SNS.
	if _, err := client.DeleteEndpoint(ctx, &sns.DeleteEndpointInput{EndpointArn: endpointARN}); err != nil {
		t.Fatalf("second DeleteEndpoint: %v", err)
	}

	_, err = client.GetEndpointAttributes(ctx, &sns.GetEndpointAttributesInput{EndpointArn: endpointARN})
	if err == nil {
		t.Fatal("expected NotFound for a deleted endpoint")
	}

	golden.New(t).Assert(t.Name()+"_get_deleted", snsErrorOf(t, err))
}

func TestSNS_PlatformEndpointRefusals(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	appARN := createSNSTestPlatformApplication(t, client, "test-platform-endpoint-refused", snsPlatformGCM, map[string]string{"PlatformCredential": pushCredential})

	endpoint, err := client.CreatePlatformEndpoint(ctx, &sns.CreatePlatformEndpointInput{PlatformApplicationArn: appARN, Token: aws.String("token-a")})
	if err != nil {
		t.Fatal(err)
	}

	other, err := client.CreatePlatformEndpoint(ctx, &sns.CreatePlatformEndpointInput{PlatformApplicationArn: appARN, Token: aws.String("token-b")})
	if err != nil {
		t.Fatal(err)
	}

	create := func(app *string, token string, attrs map[string]string) *sns.CreatePlatformEndpointInput {
		return &sns.CreatePlatformEndpointInput{PlatformApplicationArn: app, Token: aws.String(token), Attributes: attrs}
	}

	creates := map[string]*sns.CreatePlatformEndpointInput{
		"unknown_application":   create(aws.String("arn:aws:sns:us-east-1:000000000000:app/GCM/test-platform-endpoint-missing"), "t", nil),
		"not_an_application":    create(aws.String("arn:aws:sns:us-east-1:000000000000:a-topic"), "t", nil),
		"unknown_attribute":     create(appARN, "t", map[string]string{"Colour": "red"}),
		"enabled_not_boolean":   create(appARN, "t", map[string]string{snsAttrEnabled: "maybe"}),
		"user_data_over_2kb":    create(appARN, "t", map[string]string{"CustomUserData": strings.Repeat("a", 2048)}),
		"disabled_by_attribute": create(appARN, "token-a", map[string]string{snsAttrEnabled: "false"}),
	}

	got := make(map[string]snsError, len(creates))

	for name, in := range creates {
		_, err := client.CreatePlatformEndpoint(ctx, in)
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		got[name] = snsErrorOf(t, err)
	}

	// The refusal that names an endpoint carries its ARN, which differs per run.
	if refusal := got["disabled_by_attribute"]; refusal.Code != "InvalidParameter" || !strings.Contains(refusal.Message, aws.ToString(endpoint.EndpointArn)) {
		t.Errorf("disabled_by_attribute refusal = %+v, want InvalidParameter naming %s", refusal, aws.ToString(endpoint.EndpointArn))
	}

	delete(got, "disabled_by_attribute")

	golden.New(t).Assert(t.Name()+"_create", got)

	sets := map[string]*sns.SetEndpointAttributesInput{
		"unknown_attribute":   {EndpointArn: endpoint.EndpointArn, Attributes: map[string]string{"Colour": "red"}},
		"enabled_not_boolean": {EndpointArn: endpoint.EndpointArn, Attributes: map[string]string{snsAttrEnabled: "maybe"}},
		"empty_token":         {EndpointArn: endpoint.EndpointArn, Attributes: map[string]string{"Token": ""}},
		"unknown_endpoint": {
			EndpointArn: aws.String("arn:aws:sns:us-east-1:000000000000:endpoint/GCM/test-platform-endpoint-refused/00000000-0000-0000-0000-000000000000"),
			Attributes:  map[string]string{snsAttrEnabled: "true"},
		},
		"not_an_endpoint_arn": {EndpointArn: aws.String("arn:aws:sns:us-east-1:000000000000:a-topic"), Attributes: map[string]string{snsAttrEnabled: "true"}},
	}

	gotSet := make(map[string]snsError, len(sets))

	for name, in := range sets {
		_, err := client.SetEndpointAttributes(ctx, in)
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		gotSet[name] = snsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name()+"_set", gotSet)

	// A token already held by another endpoint of the application is refused.
	_, err = client.SetEndpointAttributes(ctx, &sns.SetEndpointAttributesInput{
		EndpointArn: other.EndpointArn,
		Attributes:  map[string]string{"Token": "token-a"},
	})
	if err == nil {
		t.Fatal("expected a refusal for a token another endpoint holds")
	}

	if got := snsErrorOf(t, err); got.Code != "InvalidParameter" {
		t.Errorf("error code = %q, want InvalidParameter", got.Code)
	}

	_, err = client.ListEndpointsByPlatformApplication(ctx, &sns.ListEndpointsByPlatformApplicationInput{
		PlatformApplicationArn: aws.String("arn:aws:sns:us-east-1:000000000000:app/GCM/test-platform-endpoint-missing"),
	})
	if err == nil {
		t.Fatal("expected NotFound for an unknown platform application")
	}

	golden.New(t).Assert(t.Name()+"_list_unknown_application", snsErrorOf(t, err))
}

func TestSNS_PlatformEndpointAPNSTokenIsLowercased(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	appARN := createSNSTestPlatformApplication(t, client, "test-platform-endpoint-apns", "APNS_SANDBOX", map[string]string{
		"PlatformCredential": pushCredential,
		"PlatformPrincipal":  "signing-key-id",
	})

	endpoint, err := client.CreatePlatformEndpoint(ctx, &sns.CreatePlatformEndpointInput{PlatformApplicationArn: appARN, Token: aws.String("ABCDEF0123456789")})
	if err != nil {
		t.Fatal(err)
	}

	got, err := client.GetEndpointAttributes(ctx, &sns.GetEndpointAttributesInput{EndpointArn: endpoint.EndpointArn})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), got)

	// The token is the same whatever its case, so the endpoint is the same.
	again, err := client.CreatePlatformEndpoint(ctx, &sns.CreatePlatformEndpointInput{PlatformApplicationArn: appARN, Token: aws.String("abcdef0123456789")})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(again.EndpointArn) != aws.ToString(endpoint.EndpointArn) {
		t.Errorf("create with the lowercase token returned %s, want %s", aws.ToString(again.EndpointArn), aws.ToString(endpoint.EndpointArn))
	}

	// A token that is set afterwards is lowercased too.
	if _, err := client.SetEndpointAttributes(ctx, &sns.SetEndpointAttributesInput{
		EndpointArn: endpoint.EndpointArn,
		Attributes:  map[string]string{"Token": "FEDCBA9876543210"},
	}); err != nil {
		t.Fatal(err)
	}

	got, err = client.GetEndpointAttributes(ctx, &sns.GetEndpointAttributesInput{EndpointArn: endpoint.EndpointArn})
	if err != nil {
		t.Fatal(err)
	}

	if token := got.Attributes["Token"]; token != "fedcba9876543210" {
		t.Errorf("Token = %q, want it lowercased", token)
	}
}

func TestSNS_ListPlatformApplicationsPaginates(t *testing.T) {
	client := newSNSClient(t)

	const pageSize = 100

	missing := make(map[string]bool, pageSize+1)

	for i := range pageSize + 1 {
		arn := createSNSTestPlatformApplication(t, client, fmt.Sprintf("test-paging-app-%03d", i), snsPlatformGCM, map[string]string{"PlatformCredential": pushCredential})
		missing[aws.ToString(arn)] = true
	}

	var token *string

	for {
		out, err := client.ListPlatformApplications(t.Context(), &sns.ListPlatformApplicationsInput{NextToken: token})
		if err != nil {
			t.Fatal(err)
		}

		if len(out.PlatformApplications) > pageSize {
			t.Fatalf("a page holds %d applications, want at most %d", len(out.PlatformApplications), pageSize)
		}

		for _, application := range out.PlatformApplications {
			delete(missing, aws.ToString(application.PlatformApplicationArn))
		}

		if token = out.NextToken; token == nil {
			break
		}
	}

	if len(missing) != 0 {
		t.Errorf("%d applications are on no page", len(missing))
	}
}

func TestSNS_DeletePlatformApplicationDeletesItsEndpoints(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	appARN := createSNSTestPlatformApplication(t, client, "test-platform-app-cascade", snsPlatformGCM, map[string]string{"PlatformCredential": pushCredential})

	endpoint, err := client.CreatePlatformEndpoint(ctx, &sns.CreatePlatformEndpointInput{PlatformApplicationArn: appARN, Token: aws.String("cascade-token")})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := client.DeletePlatformApplication(ctx, &sns.DeletePlatformApplicationInput{PlatformApplicationArn: appARN}); err != nil {
		t.Fatal(err)
	}

	_, err = client.GetEndpointAttributes(ctx, &sns.GetEndpointAttributesInput{EndpointArn: endpoint.EndpointArn})
	if err == nil {
		t.Fatal("expected NotFound for the endpoint of a deleted platform application")
	}

	golden.New(t).Assert(t.Name(), snsErrorOf(t, err))
}

func TestSNS_ListEndpointsByPlatformApplicationPaginates(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	appARN := createSNSTestPlatformApplication(t, client, "test-platform-endpoint-pages", snsPlatformGCM, map[string]string{"PlatformCredential": pushCredential})

	const total = 101

	want := make(map[string]bool, total)

	for i := range total {
		out, err := client.CreatePlatformEndpoint(ctx, &sns.CreatePlatformEndpointInput{
			PlatformApplicationArn: appARN,
			Token:                  aws.String(fmt.Sprintf("page-token-%03d", i)),
		})
		if err != nil {
			t.Fatal(err)
		}

		want[aws.ToString(out.EndpointArn)] = true
	}

	first, err := client.ListEndpointsByPlatformApplication(ctx, &sns.ListEndpointsByPlatformApplicationInput{PlatformApplicationArn: appARN})
	if err != nil {
		t.Fatal(err)
	}

	if len(first.Endpoints) != 100 || first.NextToken == nil {
		t.Fatalf("first page: %d endpoints, NextToken %v; want 100 and a token", len(first.Endpoints), first.NextToken)
	}

	second, err := client.ListEndpointsByPlatformApplication(ctx, &sns.ListEndpointsByPlatformApplicationInput{
		PlatformApplicationArn: appARN,
		NextToken:              first.NextToken,
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(second.Endpoints) != 1 || second.NextToken != nil {
		t.Fatalf("second page: %d endpoints, NextToken %v; want 1 and no token", len(second.Endpoints), second.NextToken)
	}

	for _, page := range [][]string{endpointARNs(first.Endpoints), endpointARNs(second.Endpoints)} {
		for _, arn := range page {
			if !want[arn] {
				t.Errorf("unexpected or repeated endpoint %s", arn)
			}

			delete(want, arn)
		}
	}

	if len(want) != 0 {
		t.Errorf("%d endpoints were never listed", len(want))
	}
}

// endpointARNs returns the ARNs of the endpoints of a listing.
func endpointARNs(endpoints []snstypes.Endpoint) []string {
	arns := make([]string, 0, len(endpoints))
	for _, endpoint := range endpoints {
		arns = append(arns, aws.ToString(endpoint.EndpointArn))
	}

	return arns
}

func TestSNS_PublishToPlatformEndpoint(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	appARN := createSNSTestPlatformApplication(t, client, "test-platform-publish", snsPlatformGCM, map[string]string{"PlatformCredential": pushCredential})

	endpoint, err := client.CreatePlatformEndpoint(ctx, &sns.CreatePlatformEndpointInput{PlatformApplicationArn: appARN, Token: aws.String("publish-token")})
	if err != nil {
		t.Fatal(err)
	}

	// kumo cannot reach the push services; the publish is accepted.
	plain, err := client.Publish(ctx, &sns.PublishInput{TargetArn: endpoint.EndpointArn, Message: aws.String("hello device")})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("MessageId", "ResultMetadata")).Assert(t.Name()+"_plain", plain)

	structured, err := client.Publish(ctx, &sns.PublishInput{
		TargetArn:        endpoint.EndpointArn,
		Message:          aws.String(`{"default":"hello","GCM":"{\"data\":{\"message\":\"hello\"}}"}`),
		MessageStructure: aws.String("json"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("MessageId", "ResultMetadata")).Assert(t.Name()+"_structured", structured)

	refusals := make(map[string]snsError)

	// An endpoint takes no message a topic would refuse.
	_, err = client.Publish(ctx, &sns.PublishInput{
		TargetArn: endpoint.EndpointArn,
		Message:   aws.String("hello"),
		Subject:   aws.String(strings.Repeat("s", 101)),
	})
	if err == nil {
		t.Fatal("expected a refusal for a subject that is too long")
	}

	refusals["subject_too_long"] = snsErrorOf(t, err)

	// Enabled is a boolean, whatever its case.
	if _, err := client.SetEndpointAttributes(ctx, &sns.SetEndpointAttributesInput{
		EndpointArn: endpoint.EndpointArn,
		Attributes:  map[string]string{snsAttrEnabled: "False"},
	}); err != nil {
		t.Fatal(err)
	}

	_, err = client.Publish(ctx, &sns.PublishInput{TargetArn: endpoint.EndpointArn, Message: aws.String("hello")})
	if err == nil {
		t.Fatal("expected EndpointDisabled")
	}

	refusals["disabled_endpoint"] = snsErrorOf(t, err)

	if _, err := client.DeleteEndpoint(ctx, &sns.DeleteEndpointInput{EndpointArn: endpoint.EndpointArn}); err != nil {
		t.Fatal(err)
	}

	_, err = client.Publish(ctx, &sns.PublishInput{TargetArn: endpoint.EndpointArn, Message: aws.String("hello")})
	if err == nil {
		t.Fatal("expected NotFound")
	}

	refusals["deleted_endpoint"] = snsErrorOf(t, err)

	golden.New(t).Assert(t.Name()+"_refusals", refusals)
}

func TestSNS_ApplicationSubscriptionToTopic(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	appARN := createSNSTestPlatformApplication(t, client, "test-platform-subscription", snsPlatformGCM, map[string]string{"PlatformCredential": pushCredential})

	endpoint, err := client.CreatePlatformEndpoint(ctx, &sns.CreatePlatformEndpointInput{PlatformApplicationArn: appARN, Token: aws.String("subscription-token")})
	if err != nil {
		t.Fatal(err)
	}

	topicARN := createSNSTestTopic(t, client, "test-platform-subscription-topic", nil)

	subscription, err := client.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: topicARN,
		Protocol: aws.String("application"),
		Endpoint: endpoint.EndpointArn,
	})
	if err != nil {
		t.Fatal(err)
	}

	attrs, err := client.GetSubscriptionAttributes(ctx, &sns.GetSubscriptionAttributesInput{SubscriptionArn: subscription.SubscriptionArn})
	if err != nil {
		t.Fatal(err)
	}

	if got := attrs.Attributes["PendingConfirmation"]; got != "false" {
		t.Errorf("PendingConfirmation = %q, want false: an application subscription is confirmed at once", got)
	}

	if _, err := client.Publish(ctx, &sns.PublishInput{TopicArn: topicARN, Message: aws.String("to the topic")}); err != nil {
		t.Fatalf("publish to a topic with an application subscription: %v", err)
	}

	// The endpoint can go while its subscription stays, as SNS leaves it.
	if _, err := client.DeleteEndpoint(ctx, &sns.DeleteEndpointInput{EndpointArn: endpoint.EndpointArn}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.Publish(ctx, &sns.PublishInput{TopicArn: topicARN, Message: aws.String("to the topic again")}); err != nil {
		t.Fatalf("publish after the endpoint was deleted: %v", err)
	}
}

func TestSNS_SMSOptOut(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	phoneNumber := aws.String("+15555550100")

	// A holder opts out by replying STOP to an SMS message, which kumo does not
	// send, so no number is opted out here.
	check, err := client.CheckIfPhoneNumberIsOptedOut(ctx, &sns.CheckIfPhoneNumberIsOptedOutInput{PhoneNumber: phoneNumber})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_check", check)

	listed, err := client.ListPhoneNumbersOptedOut(ctx, &sns.ListPhoneNumbersOptedOutInput{})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_list", listed)

	optIn, err := client.OptInPhoneNumber(ctx, &sns.OptInPhoneNumberInput{PhoneNumber: phoneNumber})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_opt_in", optIn)

	refusals := make(map[string]snsError)

	for name, number := range map[string]string{"no_plus": "15555550100", "text": "not-a-number", "too_long": "+1234567890123456"} {
		_, err := client.CheckIfPhoneNumberIsOptedOut(ctx, &sns.CheckIfPhoneNumberIsOptedOutInput{PhoneNumber: aws.String(number)})
		if err == nil {
			t.Fatalf("check %s: expected an error", name)
		}

		refusals["check_"+name] = snsErrorOf(t, err)

		_, err = client.OptInPhoneNumber(ctx, &sns.OptInPhoneNumberInput{PhoneNumber: aws.String(number)})
		if err == nil {
			t.Fatalf("opt in %s: expected an error", name)
		}

		refusals["opt_in_"+name] = snsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name()+"_refusals", refusals)
}

// TestSNS_PlatformApplicationPlatforms creates an application on every
// platform beyond GCM, with the credentials its platform has.
func TestSNS_PlatformApplicationPlatforms(t *testing.T) {
	client := newSNSClient(t)

	withPrincipal := map[string]string{"PlatformCredential": pushCredential, "PlatformPrincipal": "principal"}
	credentialOnly := map[string]string{"PlatformCredential": pushCredential}

	platforms := map[string]map[string]string{
		"ADM":               withPrincipal,
		"APNS":              withPrincipal,
		"APNS_SANDBOX":      withPrincipal,
		"APNS_VOIP":         withPrincipal,
		"APNS_VOIP_SANDBOX": withPrincipal,
		"MACOS":             withPrincipal,
		"MACOS_SANDBOX":     withPrincipal,
		"BAIDU":             withPrincipal,
		"WNS":               withPrincipal,
		"MPNS":              withPrincipal,
	}

	arns := make(map[string]string, len(platforms))

	for platform, attrs := range platforms {
		arn := createSNSTestPlatformApplication(t, client, "test-platform-kinds-"+strings.ToLower(platform), platform, attrs)
		arns[platform] = aws.ToString(arn)
	}

	golden.New(t).Assert(t.Name()+"_arns", arns)

	// Every Apple platform takes the token-based attributes.
	tokenBased := map[string]string{
		"PlatformCredential":  pushCredential,
		"PlatformPrincipal":   "signing-key-id",
		"ApplePlatformTeamID": "TEAM",
	}

	for _, platform := range []string{"APNS_VOIP", "MACOS_SANDBOX"} {
		arn := createSNSTestPlatformApplication(t, client, "test-platform-kinds-token-"+strings.ToLower(platform), platform, tokenBased)

		got, err := client.GetPlatformApplicationAttributes(t.Context(), &sns.GetPlatformApplicationAttributesInput{PlatformApplicationArn: arn})
		if err != nil {
			t.Fatal(err)
		}

		golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_token_"+strings.ToLower(platform), got)
	}

	refusals := make(map[string]snsError)

	for name, in := range map[string]*sns.CreatePlatformApplicationInput{
		"baidu_missing_principal": {Name: aws.String("test-platform-kinds-refused"), Platform: aws.String("BAIDU"), Attributes: credentialOnly},
		"wns_missing_principal":   {Name: aws.String("test-platform-kinds-refused"), Platform: aws.String("WNS"), Attributes: credentialOnly},
		"voip_missing_principal":  {Name: aws.String("test-platform-kinds-refused"), Platform: aws.String("APNS_VOIP"), Attributes: credentialOnly},
		"mpns_missing_principal":  {Name: aws.String("test-platform-kinds-refused"), Platform: aws.String("MPNS"), Attributes: credentialOnly},
		"apple_key_on_wns": {
			Name: aws.String("test-platform-kinds-refused"), Platform: aws.String("WNS"),
			Attributes: map[string]string{"PlatformCredential": pushCredential, "PlatformPrincipal": "p", "ApplePlatformTeamID": "TEAM"},
		},
	} {
		_, err := client.CreatePlatformApplication(t.Context(), in)
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		refusals[name] = snsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name()+"_refusals", refusals)
}

// TestSNS_BaiduEndpoint registers a Baidu device, which needs a ChannelId and
// a UserId and a token that holds the ChannelId.
func TestSNS_BaiduEndpoint(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	appARN := createSNSTestPlatformApplication(t, client, "test-platform-baidu-endpoint", "BAIDU", map[string]string{
		"PlatformCredential": pushCredential,
		"PlatformPrincipal":  "api-key",
	})

	refusals := make(map[string]snsError)

	for name, in := range map[string]*sns.CreatePlatformEndpointInput{
		"no_attributes":  {PlatformApplicationArn: appARN, Token: aws.String("channel-1")},
		"no_user_id":     {PlatformApplicationArn: appARN, Token: aws.String("channel-1"), Attributes: map[string]string{"ChannelId": "channel-1"}},
		"token_lacks_id": {PlatformApplicationArn: appARN, Token: aws.String("other"), Attributes: map[string]string{"ChannelId": "channel-1", "UserId": "user-1"}},
	} {
		_, err := client.CreatePlatformEndpoint(ctx, in)
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		refusals[name] = snsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name()+"_refusals", refusals)

	endpoint, err := client.CreatePlatformEndpoint(ctx, &sns.CreatePlatformEndpointInput{
		PlatformApplicationArn: appARN,
		Token:                  aws.String("channel-1"),
		Attributes:             map[string]string{"ChannelId": "channel-1", "UserId": "user-1"},
	})
	if err != nil {
		t.Fatal(err)
	}

	got, err := client.GetEndpointAttributes(ctx, &sns.GetEndpointAttributesInput{EndpointArn: endpoint.EndpointArn})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_get", got)

	// ChannelId belongs to Baidu endpoints only.
	gcmARN := createSNSTestPlatformApplication(t, client, "test-platform-baidu-other", snsPlatformGCM, map[string]string{"PlatformCredential": pushCredential})

	_, err = client.CreatePlatformEndpoint(ctx, &sns.CreatePlatformEndpointInput{
		PlatformApplicationArn: gcmARN,
		Token:                  aws.String("t"),
		Attributes:             map[string]string{"ChannelId": "channel-1"},
	})
	if err == nil {
		t.Fatal("expected a refusal for ChannelId on a GCM endpoint")
	}

	golden.New(t).Assert(t.Name()+"_channel_id_on_gcm", snsErrorOf(t, err))
}
