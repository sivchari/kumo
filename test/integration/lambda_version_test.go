//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/sivchari/golden"
)

// The tests name their functions uniquely, as version numbers are never reused
// for a name, and so compare qualifiers rather than ARNs.

const (
	lambdaAliasName = "live"
	lambdaRoleARN   = "arn:aws:iam::000000000000:role/test-role"
)

// lambdaQualifierOfARN returns what follows the function name in a Lambda ARN,
// "" when it is unqualified.
func lambdaQualifierOfARN(arn *string) string {
	_, function, _ := strings.Cut(aws.ToString(arn), ":function:")
	_, qualifier, _ := strings.Cut(function, ":")

	return qualifier
}

// publishLambdaVersion publishes a version and returns its number.
func publishLambdaVersion(t *testing.T, client *lambda.Client, functionName string) string {
	t.Helper()

	out, err := client.PublishVersion(t.Context(), &lambda.PublishVersionInput{FunctionName: aws.String(functionName)})
	if err != nil {
		t.Fatalf("PublishVersion: %v", err)
	}

	if got := lambdaQualifierOfARN(out.FunctionArn); got != aws.ToString(out.Version) {
		t.Errorf("FunctionArn %s is not qualified with version %s", aws.ToString(out.FunctionArn), aws.ToString(out.Version))
	}

	return aws.ToString(out.Version)
}

func describeLambdaFunction(t *testing.T, client *lambda.Client, functionName, description string) {
	t.Helper()

	if _, err := client.UpdateFunctionConfiguration(t.Context(), &lambda.UpdateFunctionConfigurationInput{
		FunctionName: aws.String(functionName),
		Description:  aws.String(description),
	}); err != nil {
		t.Fatalf("UpdateFunctionConfiguration: %v", err)
	}
}

// createTwoLambdaVersions creates a function with the versions "1" and "2",
// served by invokeEndpoint.
func createTwoLambdaVersions(t *testing.T, client *lambda.Client, functionName, invokeEndpoint string) {
	t.Helper()

	createLambdaWithEndpoint(t, functionName, invokeEndpoint)

	for _, version := range []string{"1", "2"} {
		describeLambdaFunction(t, client, functionName, "version "+version)

		if got := publishLambdaVersion(t, client, functionName); got != version {
			t.Fatalf("published version %s, want %s", got, version)
		}
	}
}

func createLambdaAlias(t *testing.T, client *lambda.Client, input *lambda.CreateAliasInput) *lambda.CreateAliasOutput {
	t.Helper()

	out, err := client.CreateAlias(t.Context(), input)
	if err != nil {
		t.Fatalf("CreateAlias: %v", err)
	}

	return out
}

// lambdaVersionPages lists the versions two at a time and returns each page as
// "version description".
func lambdaVersionPages(t *testing.T, client *lambda.Client, functionName string) [][]string {
	t.Helper()

	var pages [][]string

	input := &lambda.ListVersionsByFunctionInput{FunctionName: aws.String(functionName), MaxItems: aws.Int32(2)}

	for {
		out, err := client.ListVersionsByFunction(t.Context(), input)
		if err != nil {
			t.Fatalf("ListVersionsByFunction: %v", err)
		}

		page := make([]string, 0, len(out.Versions))
		for _, v := range out.Versions {
			page = append(page, aws.ToString(v.Version)+" "+aws.ToString(v.Description))

			// $LATEST too is listed under its qualified ARN.
			if got := lambdaQualifierOfARN(v.FunctionArn); got != aws.ToString(v.Version) {
				t.Errorf("version %s is listed as %s", aws.ToString(v.Version), aws.ToString(v.FunctionArn))
			}
		}

		pages = append(pages, page)

		if out.NextMarker == nil {
			return pages
		}

		input.Marker = out.NextMarker
	}
}

func TestLambda_Versions(t *testing.T) {
	client := newLambdaClient(t)
	name := uniqueName("versions")
	functionName := aws.String(name)

	createTwoLambdaVersions(t, client, name, "http://localhost:1")

	republished := publishLambdaVersion(t, client, name)
	pages := lambdaVersionPages(t, client, name)

	byQualifier, err := client.GetFunction(t.Context(), &lambda.GetFunctionInput{FunctionName: functionName, Qualifier: aws.String("1")})
	if err != nil {
		t.Fatal(err)
	}

	byName, err := client.GetFunctionConfiguration(t.Context(), &lambda.GetFunctionConfigurationInput{
		FunctionName: aws.String(name + ":2"),
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := client.DeleteFunction(t.Context(), &lambda.DeleteFunctionInput{
		FunctionName: functionName, Qualifier: aws.String("2"),
	}); err != nil {
		t.Fatal(err)
	}

	published, err := client.UpdateFunctionCode(t.Context(), &lambda.UpdateFunctionCodeInput{
		FunctionName: functionName, ZipFile: []byte("changed"), Publish: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	describeLambdaFunction(t, client, name, "draft")

	// A description given to a publish is that of the version.
	released, err := client.PublishVersion(t.Context(), &lambda.PublishVersionInput{
		FunctionName: functionName, Description: aws.String("release"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"publishedWithDescription": []string{aws.ToString(released.Version), aws.ToString(released.Description)},
		"republishedWithoutChange": republished,
		"pages":                    pages,
		"version1": []string{
			aws.ToString(byQualifier.Configuration.Version),
			aws.ToString(byQualifier.Configuration.Description),
			lambdaQualifierOfARN(byQualifier.Configuration.FunctionArn),
		},
		"version2": []string{
			aws.ToString(byName.Version),
			aws.ToString(byName.Description),
			lambdaQualifierOfARN(byName.FunctionArn),
		},
		"publishedByUpdate":    []string{aws.ToString(published.Version), lambdaQualifierOfARN(published.FunctionArn)},
		"pagesAfterDeletingV2": lambdaVersionPages(t, client, name),
	})
}

func TestLambda_PublishOnCreate(t *testing.T) {
	client := newLambdaClient(t)
	name := uniqueName("publish-on-create")

	created, err := client.CreateFunction(t.Context(), &lambda.CreateFunctionInput{
		FunctionName: aws.String(name),
		Runtime:      types.RuntimePython312,
		Role:         aws.String(lambdaRoleARN),
		Handler:      aws.String("index.handler"),
		Code:         &types.FunctionCode{ZipFile: []byte("fake-zip-content")},
		Publish:      true,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{FunctionName: aws.String(name)})
	})

	golden.New(t).Assert(t.Name(), map[string]any{
		"created": []string{aws.ToString(created.Version), lambdaQualifierOfARN(created.FunctionArn)},
		"pages":   lambdaVersionPages(t, client, name),
	})
}

func TestLambda_Aliases(t *testing.T) {
	client := newLambdaClient(t)
	name := uniqueName("aliases")
	functionName := aws.String(name)
	alias := aws.String(lambdaAliasName)
	ignore := golden.WithIgnoreFields("AliasArn", "RevisionId", "ResultMetadata")

	createTwoLambdaVersions(t, client, name, "http://localhost:1")

	create := &lambda.CreateAliasInput{
		FunctionName: functionName, Name: alias, FunctionVersion: aws.String("1"), Description: aws.String("current"),
	}
	created := createLambdaAlias(t, client, create)
	golden.New(t, ignore).Assert(t.Name()+"_create", created)

	if got := lambdaQualifierOfARN(created.AliasArn); got != lambdaAliasName {
		t.Errorf("AliasArn %s is not qualified with the alias", aws.ToString(created.AliasArn))
	}

	_, duplicateErr := client.CreateAlias(t.Context(), create)

	update := &lambda.UpdateAliasInput{
		FunctionName: functionName, Name: alias, RevisionId: aws.String("stale"),
		RoutingConfig: &types.AliasRoutingConfiguration{AdditionalVersionWeights: map[string]float64{"2": 0.5}},
	}
	_, staleErr := client.UpdateAlias(t.Context(), update)

	update.RevisionId = created.RevisionId

	updated, err := client.UpdateAlias(t.Context(), update)
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_update", updated)

	got, err := client.GetAlias(t.Context(), &lambda.GetAliasInput{FunctionName: functionName, Name: alias})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_get", got)

	// The routing alone keeps version 2 from being deleted.
	deleteVersion2 := &lambda.DeleteFunctionInput{FunctionName: functionName, Qualifier: aws.String("2")}
	_, referencedErr := client.DeleteFunction(t.Context(), deleteVersion2)

	// The update gave the alias another revision, and a change of the
	// description alone leaves the routing as it is.
	describe := &lambda.UpdateAliasInput{
		FunctionName: functionName, Name: alias, Description: aws.String("described"), RevisionId: created.RevisionId,
	}
	_, outdatedErr := client.UpdateAlias(t.Context(), describe)
	describe.RevisionId = nil

	described, err := client.UpdateAlias(t.Context(), describe)
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_described", described)

	createLambdaAlias(t, client, &lambda.CreateAliasInput{
		FunctionName: functionName, Name: aws.String("next"), FunctionVersion: aws.String("2"),
	})

	golden.New(t).Assert(t.Name()+"_refused", map[string]any{
		"duplicate":         apiErrorOf(t, duplicateErr)["Code"],
		"staleRevision":     apiErrorOf(t, staleErr)["Code"],
		"outdatedRevision":  apiErrorOf(t, outdatedErr)["Code"],
		"referencedVersion": apiErrorOf(t, referencedErr),
	})

	listed := map[string]any{
		"oneAtATime": lambdaAliasPages(t, client, &lambda.ListAliasesInput{FunctionName: functionName, MaxItems: aws.Int32(1)}),
		"ofVersion1": lambdaAliasPages(t, client, &lambda.ListAliasesInput{FunctionName: functionName, FunctionVersion: aws.String("1")}),
		"ofVersion2": lambdaAliasPages(t, client, &lambda.ListAliasesInput{FunctionName: functionName, FunctionVersion: aws.String("2")}),
	}

	if _, err := client.DeleteAlias(t.Context(), &lambda.DeleteAliasInput{FunctionName: functionName, Name: aws.String("next")}); err != nil {
		t.Fatal(err)
	}

	unweighted, err := client.UpdateAlias(t.Context(), &lambda.UpdateAliasInput{
		FunctionName: functionName, Name: alias, RoutingConfig: &types.AliasRoutingConfiguration{},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_unweighted", unweighted)

	if _, err := client.DeleteFunction(t.Context(), deleteVersion2); err != nil {
		t.Errorf("delete the version no alias references: %v", err)
	}

	deleteAlias := &lambda.DeleteAliasInput{FunctionName: functionName, Name: alias}
	for range 2 {
		if _, err := client.DeleteAlias(t.Context(), deleteAlias); err != nil {
			t.Fatalf("DeleteAlias: %v", err)
		}
	}

	_, goneErr := client.GetAlias(t.Context(), &lambda.GetAliasInput{FunctionName: functionName, Name: alias})
	listed["deleted"] = apiErrorOf(t, goneErr)["Code"]
	listed["afterDeletion"] = lambdaAliasPages(t, client, &lambda.ListAliasesInput{FunctionName: functionName})

	golden.New(t).Assert(t.Name()+"_list", listed)
}

// lambdaAliasPages follows the pages of an alias listing and returns the names
// on each.
func lambdaAliasPages(t *testing.T, client *lambda.Client, input *lambda.ListAliasesInput) [][]string {
	t.Helper()

	var pages [][]string

	for {
		out, err := client.ListAliases(t.Context(), input)
		if err != nil {
			t.Fatalf("ListAliases: %v", err)
		}

		page := make([]string, 0, len(out.Aliases))
		for _, a := range out.Aliases {
			page = append(page, aws.ToString(a.Name))
		}

		pages = append(pages, page)

		if out.NextMarker == nil {
			return pages
		}

		input.Marker = out.NextMarker
	}
}

func TestLambda_QualifiedInvoke(t *testing.T) {
	client := newLambdaClient(t)
	name := uniqueName("qualified-invoke")
	functionName := aws.String(name)

	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`"served"`))
	}))
	t.Cleanup(endpoint.Close)

	createTwoLambdaVersions(t, client, name, endpoint.URL)

	// Weights of one and zero make the version the alias reaches certain.
	for alias, weight := range map[string]float64{lambdaAliasName: 1, "pinned": 0} {
		createLambdaAlias(t, client, &lambda.CreateAliasInput{
			FunctionName: functionName, Name: aws.String(alias), FunctionVersion: aws.String("1"),
			RoutingConfig: &types.AliasRoutingConfiguration{AdditionalVersionWeights: map[string]float64{"2": weight}},
		})
	}

	served := map[string]string{}

	for _, target := range []struct{ name, qualifier string }{
		{name: name},
		{name: name, qualifier: "1"},
		{name: name + ":2"},
		{name: name, qualifier: lambdaAliasName},
		{name: name + ":pinned"},
	} {
		input := &lambda.InvokeInput{FunctionName: aws.String(target.name)}
		if target.qualifier != "" {
			input.Qualifier = aws.String(target.qualifier)
		}

		out, err := client.Invoke(t.Context(), input)
		if err != nil {
			t.Fatalf("Invoke %+v: %v", target, err)
		}

		key := strings.TrimPrefix(target.name, name) + " " + target.qualifier
		served[key] = aws.ToString(out.ExecutedVersion) + " " + string(out.Payload)
	}

	_, err := client.Invoke(t.Context(), &lambda.InvokeInput{FunctionName: functionName, Qualifier: aws.String("ghost")})
	served["unknown"] = apiErrorOf(t, err)["Code"]

	golden.New(t).Assert(t.Name(), served)
}

func TestLambda_AliasResources(t *testing.T) {
	client := newLambdaClient(t)
	name := uniqueName("alias-resources")
	functionName := aws.String(name)
	alias := aws.String(lambdaAliasName)

	createTwoLambdaVersions(t, client, name, "http://localhost:1")
	createLambdaAlias(t, client, &lambda.CreateAliasInput{FunctionName: functionName, Name: alias, FunctionVersion: aws.String("1")})

	if _, err := client.AddPermission(t.Context(), &lambda.AddPermissionInput{
		FunctionName: functionName, Qualifier: alias, StatementId: aws.String("aliased"),
		Action: aws.String("lambda:InvokeFunction"), Principal: aws.String("s3.amazonaws.com"),
	}); err != nil {
		t.Fatal(err)
	}

	_, unqualifiedPolicyErr := client.GetPolicy(t.Context(), &lambda.GetPolicyInput{FunctionName: functionName})

	_, versionURLErr := client.CreateFunctionUrlConfig(t.Context(), &lambda.CreateFunctionUrlConfigInput{
		FunctionName: functionName, Qualifier: aws.String("1"), AuthType: types.FunctionUrlAuthTypeNone,
	})

	url, err := client.CreateFunctionUrlConfig(t.Context(), &lambda.CreateFunctionUrlConfigInput{
		FunctionName: functionName, Qualifier: alias, AuthType: types.FunctionUrlAuthTypeNone,
	})
	if err != nil {
		t.Fatal(err)
	}

	mapping, err := client.CreateEventSourceMapping(t.Context(), &lambda.CreateEventSourceMappingInput{
		FunctionName:   aws.String(name + ":" + lambdaAliasName),
		EventSourceArn: aws.String("arn:aws:sqs:us-east-1:000000000000:" + name),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteEventSourceMapping(context.Background(), &lambda.DeleteEventSourceMappingInput{UUID: mapping.UUID})
	})

	resources := map[string]any{
		"policyResource":    lambdaPolicyResourceQualifiers(t, client, functionName, alias),
		"unqualifiedPolicy": apiErrorOf(t, unqualifiedPolicyErr)["Code"],
		"versionURL":        apiErrorOf(t, versionURLErr)["Code"],
		"url":               lambdaQualifierOfARN(url.FunctionArn),
		"mapping":           lambdaQualifierOfARN(mapping.FunctionArn),
	}

	if _, err := client.DeleteAlias(t.Context(), &lambda.DeleteAliasInput{FunctionName: functionName, Name: alias}); err != nil {
		t.Fatal(err)
	}

	_, deletedURLErr := client.GetFunctionUrlConfig(t.Context(), &lambda.GetFunctionUrlConfigInput{
		FunctionName: functionName, Qualifier: alias,
	})
	resources["urlOfDeletedAlias"] = apiErrorOf(t, deletedURLErr)["Code"]

	golden.New(t).Assert(t.Name(), resources)
}

// A subscription to an alias delivers each message once, and nothing once the
// alias is gone. Events for one function arrive in the order they were
// accepted, so the invocation that follows a publish closes it.
func TestLambda_SNSToAlias(t *testing.T) {
	received := make(chan string, 8)
	target := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received <- string(body)
	}))
	t.Cleanup(target.Close)

	client := newLambdaClient(t)
	name := uniqueName("sns-alias")
	functionName := aws.String(name)
	createLambdaWithEndpoint(t, name, target.URL)
	publishLambdaVersion(t, client, name)
	alias := createLambdaAlias(t, client, &lambda.CreateAliasInput{
		FunctionName: functionName, Name: aws.String(lambdaAliasName), FunctionVersion: aws.String("1"),
	})

	topicARN, publish := newSubscribedTopic(t, name, aws.ToString(alias.AliasArn))

	// deliveries returns what reached the function for one published message.
	deliveries := func(message string) []string {
		publish(message)

		if _, err := client.Invoke(t.Context(), &lambda.InvokeInput{
			FunctionName:   functionName,
			InvocationType: types.InvocationTypeEvent,
			Payload:        []byte(`{"marker":true}`),
		}); err != nil {
			t.Fatalf("invoke the marker: %v", err)
		}

		var events []string

		for {
			select {
			case body := <-received:
				if body == `{"marker":true}` {
					return events
				}

				events = append(events, body)
			case <-time.After(10 * time.Second):
				t.Fatalf("the marker after %q never arrived; got %v", message, events)
			}
		}
	}

	if events := deliveries("aliased"); len(events) != 1 || !strings.Contains(events[0], topicARN) {
		t.Errorf("deliveries to the alias = %v, want one from %s", events, topicARN)
	}

	if _, err := client.DeleteAlias(t.Context(), &lambda.DeleteAliasInput{
		FunctionName: functionName, Name: alias.Name,
	}); err != nil {
		t.Fatalf("DeleteAlias: %v", err)
	}

	if events := deliveries("after deletion"); len(events) != 0 {
		t.Errorf("deliveries after the alias was deleted = %v, want none", events)
	}
}

// newSubscribedTopic creates a topic with one lambda subscription to
// functionARN and returns its ARN and how to publish to it.
func newSubscribedTopic(t *testing.T, topicName, functionARN string) (string, func(message string)) {
	t.Helper()

	client := newSNSClient(t)

	topic, err := client.CreateTopic(t.Context(), &sns.CreateTopicInput{Name: aws.String(topicName)})
	if err != nil {
		t.Fatalf("CreateTopic: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTopic(context.Background(), &sns.DeleteTopicInput{TopicArn: topic.TopicArn})
	})

	sub, err := client.Subscribe(t.Context(), &sns.SubscribeInput{
		TopicArn:              topic.TopicArn,
		Protocol:              aws.String("lambda"),
		Endpoint:              aws.String(functionARN),
		ReturnSubscriptionArn: true,
	})
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.Unsubscribe(context.Background(), &sns.UnsubscribeInput{SubscriptionArn: sub.SubscriptionArn})
	})

	return aws.ToString(topic.TopicArn), func(message string) {
		t.Helper()

		if _, err := client.Publish(t.Context(), &sns.PublishInput{
			TopicArn: topic.TopicArn, Message: aws.String(message),
		}); err != nil {
			t.Fatalf("Publish: %v", err)
		}
	}
}

// lambdaPolicyResourceQualifiers returns the qualifier of each statement's
// resource in a policy.
func lambdaPolicyResourceQualifiers(t *testing.T, client *lambda.Client, functionName, qualifier *string) []string {
	t.Helper()

	out, err := client.GetPolicy(t.Context(), &lambda.GetPolicyInput{FunctionName: functionName, Qualifier: qualifier})
	if err != nil {
		t.Fatalf("GetPolicy: %v", err)
	}

	var policy struct {
		Statement []struct {
			Resource string `json:"Resource"`
		} `json:"Statement"`
	}
	if err := json.Unmarshal([]byte(aws.ToString(out.Policy)), &policy); err != nil {
		t.Fatalf("decode policy: %v", err)
	}

	qualifiers := make([]string, 0, len(policy.Statement))
	for _, statement := range policy.Statement {
		qualifiers = append(qualifiers, lambdaQualifierOfARN(aws.String(statement.Resource)))
	}

	return qualifiers
}
