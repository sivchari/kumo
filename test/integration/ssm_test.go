//go:build integration

package integration

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/sivchari/golden"
)

func newSSMClient(t *testing.T) *ssm.Client {
	t.Helper()

	return ssm.NewFromConfig(awsConfig(t), func(o *ssm.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// ssmDelete deletes the parameters when the test ends.
func ssmDelete(t *testing.T, client *ssm.Client, names ...string) {
	t.Helper()

	t.Cleanup(func() {
		for _, name := range names {
			_, _ = client.DeleteParameter(context.Background(), &ssm.DeleteParameterInput{Name: aws.String(name)})
		}
	})
}

func TestSSM_ParameterLifecycle(t *testing.T) {
	client := newSSMClient(t)
	ctx := t.Context()
	name := aws.String("/zz-lifecycle/param")
	byName := []types.ParameterStringFilter{ssmFilter("Name", "", *name)}

	ssmDelete(t, client, *name)

	put := func(in *ssm.PutParameterInput) error {
		in.Name = name
		_, err := client.PutParameter(ctx, in)

		return err
	}
	// read records what GetParameter and DescribeParameters report.
	read := func(step string) {
		t.Helper()

		got, err := client.GetParameter(ctx, &ssm.GetParameterInput{Name: name})
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}

		if modified := got.Parameter.LastModifiedDate; modified == nil || time.Since(*modified).Abs() > time.Minute {
			t.Errorf("%s: LastModifiedDate = %v, want now", step, modified)
		}

		golden.New(t, golden.WithIgnoreFields("LastModifiedDate", "ResultMetadata")).Assert(t.Name()+"_"+step, got)

		described, err := client.DescribeParameters(ctx, &ssm.DescribeParametersInput{ParameterFilters: byName})
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}

		golden.New(t, golden.WithIgnoreFields("LastModifiedDate", "ResultMetadata")).Assert(t.Name()+"_"+step+"_described", described)

		for _, p := range described.Parameters {
			if modified := p.LastModifiedDate; modified == nil || time.Since(*modified).Abs() > time.Minute {
				t.Errorf("%s: DescribeParameters LastModifiedDate = %v, want now", step, modified)
			}
		}
	}

	if err := put(&ssm.PutParameterInput{
		Value: aws.String("one"), Type: types.ParameterTypeString, Description: aws.String("first"),
	}); err != nil {
		t.Fatal(err)
	}

	read("created")

	golden.New(t).Assert(t.Name()+"_put_again", apiErrorOf(t, put(&ssm.PutParameterInput{
		Value: aws.String("two"), Type: types.ParameterTypeString,
	})))

	// The SDK sends an empty value, which AWS refuses.
	if err := put(&ssm.PutParameterInput{Value: aws.String(""), Overwrite: aws.Bool(true)}); err == nil {
		t.Error("PutParameter accepted an empty Value")
	}

	if _, err := client.PutParameter(ctx, &ssm.PutParameterInput{
		Name: aws.String(""), Value: aws.String("v"), Type: types.ParameterTypeString,
	}); err == nil {
		t.Error("PutParameter accepted an empty Name")
	}

	// An overwrite that names no type keeps it.
	overwritten, err := client.PutParameter(ctx, &ssm.PutParameterInput{
		Name: name, Value: aws.String("two"), Overwrite: aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_overwritten", overwritten)

	if err := put(&ssm.PutParameterInput{
		Value: aws.String("a,b"), Type: types.ParameterTypeStringList, Overwrite: aws.Bool(true),
		Description: aws.String("last"), Tier: types.ParameterTierAdvanced,
	}); err != nil {
		t.Fatal(err)
	}

	read("changed")

	// An overwrite that names only a value keeps the description and the tier.
	if err := put(&ssm.PutParameterInput{Value: aws.String("c,d"), Overwrite: aws.Bool(true)}); err != nil {
		t.Fatal(err)
	}

	read("kept")

	golden.New(t).Assert(t.Name()+"_downgrade", apiErrorOf(t, put(&ssm.PutParameterInput{
		Value: aws.String("e"), Overwrite: aws.Bool(true), Tier: types.ParameterTierStandard,
	})))

	// Intelligent-Tiering never takes an advanced parameter back, and an empty
	// description clears the one there is.
	if err := put(&ssm.PutParameterInput{
		Value: aws.String("f"), Overwrite: aws.Bool(true),
		Tier: types.ParameterTierIntelligentTiering, Description: aws.String(""),
	}); err != nil {
		t.Fatal(err)
	}

	read("cleared")

	if _, err := client.DeleteParameter(ctx, &ssm.DeleteParameterInput{Name: name}); err != nil {
		t.Fatal(err)
	}

	_, err = client.GetParameter(ctx, &ssm.GetParameterInput{Name: name})
	golden.New(t).Assert(t.Name()+"_get_deleted", apiErrorOf(t, err))

	_, err = client.DeleteParameter(ctx, &ssm.DeleteParameterInput{Name: name})
	golden.New(t).Assert(t.Name()+"_delete_again", apiErrorOf(t, err))
}

// An overwrite keeps the data type, and Intelligent-Tiering picks the tier the
// value needs.
func TestSSM_DataTypeAndTier(t *testing.T) {
	client := newSSMClient(t)
	ctx := t.Context()
	image := aws.String("/zz-data-type/image")
	small := aws.String("/zz-data-type/small")
	large := aws.String("/zz-data-type/large")

	ssmDelete(t, client, *image, *small, *large)

	for _, in := range []*ssm.PutParameterInput{
		{Name: image, Value: aws.String("ami-0123456789"), Type: types.ParameterTypeString, DataType: aws.String("aws:ec2:image")},
		{Name: image, Value: aws.String("ami-9876543210"), Overwrite: aws.Bool(true)},
	} {
		if _, err := client.PutParameter(ctx, in); err != nil {
			t.Fatal(err)
		}
	}

	got, err := client.GetParameter(ctx, &ssm.GetParameterInput{Name: image})
	if err != nil {
		t.Fatal(err)
	}

	if dataType := aws.ToString(got.Parameter.DataType); dataType != "aws:ec2:image" {
		t.Errorf("DataType after an overwrite = %q, want aws:ec2:image", dataType)
	}

	for name, value := range map[*string]string{small: "v", large: strings.Repeat("v", 4097)} {
		out, err := client.PutParameter(ctx, &ssm.PutParameterInput{
			Name: name, Value: aws.String(value), Type: types.ParameterTypeString, Tier: types.ParameterTierIntelligentTiering,
		})
		if err != nil {
			t.Fatal(err)
		}

		want := types.ParameterTierStandard
		if name == large {
			want = types.ParameterTierAdvanced
		}

		if out.Tier != want {
			t.Errorf("%s: tier = %q, want %q", *name, out.Tier, want)
		}
	}
}

func TestSSM_PutParameterRefused(t *testing.T) {
	client := newSSMClient(t)
	ctx := t.Context()
	existing := "/zz-refused/existing"

	ssmDelete(t, client, existing)

	put := func(in ssm.PutParameterInput) error {
		if in.Value == nil {
			in.Value = aws.String("v")
		}

		_, err := client.PutParameter(ctx, &in)

		return err
	}
	text := types.ParameterTypeString
	named := func(name string) ssm.PutParameterInput {
		return ssm.PutParameterInput{Name: aws.String(name), Type: text}
	}
	overwrite := func(in ssm.PutParameterInput) ssm.PutParameterInput {
		in.Name, in.Overwrite = aws.String(existing), aws.Bool(true)

		return in
	}

	if err := put(ssm.PutParameterInput{Name: aws.String(existing), Type: text}); err != nil {
		t.Fatal(err)
	}

	refused := map[string]map[string]string{}

	for name, in := range map[string]ssm.PutParameterInput{
		"no_type":           {},
		"unknown_type":      {Type: "Bogus"},
		"unknown_tier":      {Type: text, Tier: "Gold"},
		"space":             named("/zz-refused/a b"),
		"at_sign":           named("/zz-refused/a@b"),
		"aws_name":          named("AWS-zz-refused"),
		"ssm_name":          named("ssm-zz-refused"),
		"aws_path":          named("/aws/zz-refused"),
		"ssm_path":          named("/Ssm/zz-refused"),
		"sixteen_levels":    named("/zz-refused" + strings.Repeat("/l", 15) + "/name"),
		"long_name":         named("/zz-refused/" + strings.Repeat("n", 2048)),
		"large_standard":    {Type: text, Value: aws.String(strings.Repeat("v", 4097))},
		"large_advanced":    {Type: text, Value: aws.String(strings.Repeat("v", 8193)), Tier: types.ParameterTierAdvanced},
		"large_overwrite":   overwrite(ssm.PutParameterInput{Value: aws.String(strings.Repeat("v", 4097))}),
		"long_description":  {Type: text, Description: aws.String(strings.Repeat("d", 1025))},
		"key_for_a_string":  {Type: text, KeyId: aws.String("alias/zz")},
		"key_for_overwrite": overwrite(ssm.PutParameterInput{KeyId: aws.String("alias/zz")}),
	} {
		// A name of its own keeps a row that is wrongly accepted from changing
		// what the others answer.
		if in.Name == nil {
			in.Name = aws.String("/zz-refused/" + name)
		}

		refused[name] = apiErrorOf(t, put(in))
	}

	golden.New(t).Assert(t.Name()+"_refused", refused)
}

// The limits themselves are accepted, and so is a public parameter's name,
// which kumo lets a caller provide.
func TestSSM_PutParameterAtTheLimits(t *testing.T) {
	client := newSSMClient(t)
	ctx := t.Context()

	for _, in := range []*ssm.PutParameterInput{
		{Name: aws.String("/zz-limit" + strings.Repeat("/l", 14) + "/Az09_.-")},
		{Name: aws.String("zz-limit-standard"), Value: aws.String(strings.Repeat("é", 4096))},
		{Name: aws.String("zz-limit-advanced"), Value: aws.String(strings.Repeat("v", 8192)), Tier: types.ParameterTierAdvanced},
		{Name: aws.String("zz-limit-description"), Description: aws.String(strings.Repeat("d", 1024))},
		{Name: aws.String("/aws/service/zz-limit/own")},
	} {
		if in.Value == nil {
			in.Value = aws.String("v")
		}

		in.Type = types.ParameterTypeString

		ssmDelete(t, client, *in.Name)

		if _, err := client.PutParameter(ctx, in); err != nil {
			t.Errorf("%s: %v", *in.Name, err)
		}
	}
}

func TestSSM_SecureString(t *testing.T) {
	client := newSSMClient(t)
	ctx := t.Context()
	name := aws.String("/zz-secure/param")
	// The "!" is not in the base64 alphabet, so an opaque value cannot hold it.
	value := "s3cret!"

	ssmDelete(t, client, *name)

	put := func(in *ssm.PutParameterInput) {
		t.Helper()

		in.Name, in.Value = name, aws.String(value)
		if _, err := client.PutParameter(ctx, in); err != nil {
			t.Fatal(err)
		}
	}

	put(&ssm.PutParameterInput{Type: types.ParameterTypeSecureString})

	for _, decrypt := range []bool{false, true} {
		one, err := client.GetParameter(ctx, &ssm.GetParameterInput{Name: name, WithDecryption: aws.Bool(decrypt)})
		if err != nil {
			t.Fatal(err)
		}

		many, err := client.GetParameters(ctx, &ssm.GetParametersInput{Names: []string{*name}, WithDecryption: aws.Bool(decrypt)})
		if err != nil || len(many.Parameters) != 1 {
			t.Fatalf("GetParameters: %v", err)
		}

		byPath, err := client.GetParametersByPath(ctx, &ssm.GetParametersByPathInput{Path: aws.String("/zz-secure"), WithDecryption: aws.Bool(decrypt)})
		if err != nil || len(byPath.Parameters) != 1 {
			t.Fatalf("GetParametersByPath: %v", err)
		}

		for read, got := range map[string]types.Parameter{
			"GetParameter": *one.Parameter, "GetParameters": many.Parameters[0], "GetParametersByPath": byPath.Parameters[0],
		} {
			plain := aws.ToString(got.Value) == value
			if plain != decrypt || (!decrypt && strings.Contains(aws.ToString(got.Value), value)) {
				t.Errorf("%s with decryption %v: value %q", read, decrypt, aws.ToString(got.Value))
			}
		}
	}

	// opaque is what a read without decryption answers, decoded.
	opaque := func() string {
		t.Helper()

		out, err := client.GetParameter(ctx, &ssm.GetParameterInput{Name: name})
		if err != nil {
			t.Fatal(err)
		}

		data, err := base64.StdEncoding.DecodeString(aws.ToString(out.Parameter.Value))
		if err != nil || strings.Contains(string(data), value) {
			t.Fatalf("value without decryption = %q: %v", aws.ToString(out.Parameter.Value), err)
		}

		return string(data)
	}
	first := opaque()

	if again := opaque(); again != first || !strings.HasPrefix(first, "alias/aws/ssm") {
		t.Errorf("opaque value = %q then %q, want one that names the default key", first, again)
	}

	put(&ssm.PutParameterInput{Overwrite: aws.Bool(true)})

	if got := opaque(); got == first {
		t.Errorf("opaque value of a new version = %q, want another one", got)
	}

	// keyID is the KMS key DescribeParameters reports.
	keyID := func() string {
		out, err := client.DescribeParameters(ctx, &ssm.DescribeParametersInput{
			ParameterFilters: []types.ParameterStringFilter{ssmFilter("Name", "", *name)},
		})
		if err != nil || len(out.Parameters) != 1 {
			t.Fatalf("DescribeParameters: %v", err)
		}

		return aws.ToString(out.Parameters[0].KeyId)
	}
	keys := []string{keyID()}

	for _, in := range []*ssm.PutParameterInput{
		{KeyId: aws.String("alias/zz-own")},
		// The key stays when the overwrite names none.
		{},
		{Type: types.ParameterTypeString},
		// A String has no key to hand on.
		{Type: types.ParameterTypeSecureString},
	} {
		in.Overwrite = aws.Bool(true)
		put(in)

		keys = append(keys, keyID())
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name()+"_keys", keys)

	put(&ssm.PutParameterInput{Overwrite: aws.Bool(true), KeyId: aws.String("alias/zz-own")})

	if got := opaque(); !strings.HasPrefix(got, "alias/zz-own") {
		t.Errorf("opaque value = %q, want one that names the parameter's key", got)
	}
}

func TestSSM_GetParameters(t *testing.T) {
	client := newSSMClient(t)
	ctx := t.Context()

	params := []struct {
		name  string
		value string
	}{
		{"/test/multi/param1", "value1"},
		{"/test/multi/param2", "value2"},
		{"/test/multi/param3", "value3"},
	}

	// Put parameters.
	for _, p := range params {
		_, err := client.PutParameter(ctx, &ssm.PutParameterInput{
			Name:  aws.String(p.name),
			Value: aws.String(p.value),
			Type:  types.ParameterTypeString,
		})
		if err != nil {
			t.Fatal(err)
		}

		ssmDelete(t, client, p.name)
	}

	// Get parameters including one invalid.
	names := []string{"/test/multi/param1", "/test/multi/param2", "/test/multi/nonexistent"}
	getOutput, err := client.GetParameters(ctx, &ssm.GetParametersInput{
		Names: names,
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ARN", "LastModifiedDate", "ResultMetadata")).Assert(t.Name(), getOutput)
}

func TestSSM_GetParametersByPath(t *testing.T) {
	client := newSSMClient(t)
	ctx := t.Context()

	params := []struct {
		name  string
		value string
	}{
		{"/myapp/config/param1", "value1"},
		{"/myapp/config/param2", "value2"},
		{"/myapp/config/nested/param3", "value3"},
		{"no_slash_param", "value4"},
	}

	// Put parameters.
	for _, p := range params {
		_, err := client.PutParameter(ctx, &ssm.PutParameterInput{
			Name:  aws.String(p.name),
			Value: aws.String(p.value),
			Type:  types.ParameterTypeString,
		})
		if err != nil {
			t.Fatal(err)
		}

		ssmDelete(t, client, p.name)
	}

	// Get by path non-recursive.
	getOutput, err := client.GetParametersByPath(ctx, &ssm.GetParametersByPathInput{
		Path: aws.String("/myapp/config"),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ARN", "LastModifiedDate", "ResultMetadata")).Assert(t.Name()+"_nonrecursive", getOutput)

	// Get by path recursive.
	getOutput, err = client.GetParametersByPath(ctx, &ssm.GetParametersByPathInput{
		Path:      aws.String("/myapp/config"),
		Recursive: aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ARN", "LastModifiedDate", "ResultMetadata")).Assert(t.Name()+"_recursive", getOutput)

	// The root holds the parameter without a leading slash too. Other tests
	// store parameters of their own, so only this one is looked for.
	paginator := ssm.NewGetParametersByPathPaginator(client, &ssm.GetParametersByPathInput{Path: aws.String("/")})

	var atRoot []string

	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			t.Fatal(err)
		}

		for _, p := range page.Parameters {
			if !strings.HasPrefix(aws.ToString(p.Name), "/") {
				atRoot = append(atRoot, aws.ToString(p.Name))
			}
		}
	}

	golden.New(t).Assert(t.Name()+"_root", atRoot)
}

func TestSSM_DeleteParameters(t *testing.T) {
	client := newSSMClient(t)
	ctx := t.Context()

	params := []string{"/test/delete/param1", "/test/delete/param2"}

	// Put parameters.
	for _, name := range params {
		_, err := client.PutParameter(ctx, &ssm.PutParameterInput{
			Name:  aws.String(name),
			Value: aws.String("test-value"),
			Type:  types.ParameterTypeString,
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	// Delete parameters including one that doesn't exist.
	names := append(params, "/test/delete/nonexistent")
	deleteOutput, err := client.DeleteParameters(ctx, &ssm.DeleteParametersInput{
		Names: names,
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), deleteOutput)

	left, err := client.GetParameters(ctx, &ssm.GetParametersInput{Names: params})
	if err != nil {
		t.Fatal(err)
	}

	if len(left.Parameters) != 0 {
		t.Errorf("%d parameters are left after DeleteParameters", len(left.Parameters))
	}
}

// A batch takes ten names, and a name given twice counts once in the answer.
func TestSSM_BatchNames(t *testing.T) {
	client := newSSMClient(t)
	ctx := t.Context()
	name := "/zz-batch/one"
	twice := []string{name, name, "/zz-batch/none", "/zz-batch/none"}

	ssmDelete(t, client, name)

	if _, err := client.PutParameter(ctx, &ssm.PutParameterInput{
		Name: aws.String(name), Value: aws.String("v"), Type: types.ParameterTypeString,
	}); err != nil {
		t.Fatal(err)
	}

	got, err := client.GetParameters(ctx, &ssm.GetParametersInput{Names: twice})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("LastModifiedDate", "ResultMetadata")).Assert(t.Name()+"_get_twice", got)

	ten := []string{name}
	for i := range 9 {
		ten = append(ten, fmt.Sprintf("/zz-batch/missing-%d", i))
	}

	if _, err := client.GetParameters(ctx, &ssm.GetParametersInput{Names: ten}); err != nil {
		t.Errorf("GetParameters of ten names: %v", err)
	}

	eleven := append([]string{"/zz-batch/more"}, ten...)

	_, err = client.GetParameters(ctx, &ssm.GetParametersInput{Names: eleven})
	golden.New(t).Assert(t.Name()+"_get_eleven", apiErrorOf(t, err))

	_, err = client.DeleteParameters(ctx, &ssm.DeleteParametersInput{Names: eleven})
	golden.New(t).Assert(t.Name()+"_delete_eleven", apiErrorOf(t, err))

	deleted, err := client.DeleteParameters(ctx, &ssm.DeleteParametersInput{Names: twice})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_delete_twice", deleted)
}

// A parameter is read by its name or ARN, either one alone or followed by a
// version.
func TestSSM_Selectors(t *testing.T) {
	client := newSSMClient(t)
	ctx := t.Context()
	name, flat := "/zz-select/param", "zz-select-flat"
	arn := "arn:aws:ssm:us-east-1:000000000000:parameter" + name

	ssmDelete(t, client, name, flat)

	put := func(name, value string) {
		t.Helper()

		if _, err := client.PutParameter(ctx, &ssm.PutParameterInput{
			Name: aws.String(name), Value: aws.String(value), Type: types.ParameterTypeString, Overwrite: aws.Bool(true),
		}); err != nil {
			t.Fatal(err)
		}
	}
	read := func(references ...string) map[string]any {
		t.Helper()

		got := map[string]any{}

		for _, reference := range references {
			out, err := client.GetParameter(ctx, &ssm.GetParameterInput{Name: aws.String(reference)})
			if err != nil {
				got[reference] = apiErrorOf(t, err)

				continue
			}

			p := out.Parameter
			got[reference] = []any{aws.ToString(p.Name), aws.ToString(p.Value), p.Version, aws.ToString(p.Selector)}
		}

		return got
	}

	for _, value := range []string{"one", "two", "three"} {
		put(name, value)
	}

	put(flat, "flat")

	golden.New(t).Assert(t.Name()+"_read", read(
		name, name+":1", name+":2", name+":3", name+":4", name+":unknown", name+":",
		arn, arn+":2", flat+":1",
		"arn:aws:ssm:us-east-1:000000000000:parameter/"+flat,
		"arn:aws:ssm:us-east-1:111111111111:parameter"+name,
		"arn:aws:ssm:eu-west-1:000000000000:parameter"+name,
		"arn:aws:s3:us-east-1:000000000000:parameter"+name,
	))

	many, err := client.GetParameters(ctx, &ssm.GetParametersInput{
		Names: []string{name + ":1", name + ":9", name, arn + ":2"},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("LastModifiedDate", "ResultMetadata")).Assert(t.Name()+"_get_many", many)

	// A deleted parameter takes its versions with it.
	if _, err := client.DeleteParameter(ctx, &ssm.DeleteParameterInput{Name: aws.String(name)}); err != nil {
		t.Fatal(err)
	}

	put(name, "again")
	golden.New(t).Assert(t.Name()+"_recreated", read(name+":1", name+":2"))
}

// A parameter keeps its last hundred versions.
func TestSSM_VersionLimit(t *testing.T) {
	client := newSSMClient(t)
	ctx := t.Context()
	name := "/zz-select/many"

	ssmDelete(t, client, name)

	for i := range 101 {
		if _, err := client.PutParameter(ctx, &ssm.PutParameterInput{
			Name: aws.String(name), Value: aws.String(fmt.Sprint(i + 1)), Type: types.ParameterTypeString,
			Overwrite: aws.Bool(true),
		}); err != nil {
			t.Fatal(err)
		}
	}

	_, err := client.GetParameter(ctx, &ssm.GetParameterInput{Name: aws.String(name + ":1")})
	golden.New(t).Assert(t.Name()+"_oldest", apiErrorOf(t, err))

	kept, err := client.GetParameter(ctx, &ssm.GetParameterInput{Name: aws.String(name + ":2")})
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(kept.Parameter.Value); got != "2" {
		t.Errorf("version 2 = %q, want %q", got, "2")
	}

	// A labelled version is not dropped to make room for a new one.
	label := func(version *int64) {
		t.Helper()

		if _, err := client.LabelParameterVersion(ctx, &ssm.LabelParameterVersionInput{
			Name: aws.String(name), ParameterVersion: version, Labels: []string{"keep"},
		}); err != nil {
			t.Fatal(err)
		}
	}
	put := func() error {
		_, err := client.PutParameter(ctx, &ssm.PutParameterInput{
			Name: aws.String(name), Value: aws.String("more"), Overwrite: aws.Bool(true),
		})

		return err
	}

	label(aws.Int64(2))
	golden.New(t).Assert(t.Name()+"_labelled", apiErrorOf(t, put()))
	label(nil)

	if err := put(); err != nil {
		t.Errorf("PutParameter after the label moved: %v", err)
	}
}

// The history of a parameter lists its versions, the values masked unless
// decryption is asked for.
func TestSSM_GetParameterHistory(t *testing.T) {
	client := newSSMClient(t)
	ctx := t.Context()
	name := "/zz-history/param"

	ssmDelete(t, client, name)

	put := func(value, description string) {
		t.Helper()

		if _, err := client.PutParameter(ctx, &ssm.PutParameterInput{
			Name: aws.String(name), Value: aws.String(value), Type: types.ParameterTypeSecureString,
			Description: aws.String(description), Overwrite: aws.Bool(true),
		}); err != nil {
			t.Fatal(err)
		}
	}
	history := func(in ssm.GetParameterHistoryInput) *ssm.GetParameterHistoryOutput {
		t.Helper()

		if in.Name == nil {
			in.Name = aws.String(name)
		}

		out, err := client.GetParameterHistory(ctx, &in)
		if err != nil {
			t.Fatal(err)
		}

		return out
	}

	put("s3cret-one", "first")
	put("s3cret-two", "second")
	put("s3cret-three", "third")

	first := history(ssm.GetParameterHistoryInput{MaxResults: aws.Int32(2)})

	for _, version := range first.Parameters {
		if strings.Contains(aws.ToString(version.Value), "s3cret") {
			t.Errorf("version %d shows its plaintext without decryption", version.Version)
		}
	}

	golden.New(t, golden.WithIgnoreFields("LastModifiedDate", "Value", "ResultMetadata")).Assert(t.Name()+"_first", first)

	// A token stays good while versions are added.
	put("s3cret-four", "fourth")

	rest := history(ssm.GetParameterHistoryInput{
		Name:      aws.String("arn:aws:ssm:us-east-1:000000000000:parameter" + name),
		NextToken: first.NextToken, WithDecryption: aws.Bool(true),
	})
	golden.New(t, golden.WithIgnoreFields("LastModifiedDate", "ResultMetadata")).Assert(t.Name()+"_rest", rest)

	refused := map[string]map[string]string{}

	for label, in := range map[string]ssm.GetParameterHistoryInput{
		"missing":   {Name: aws.String("/zz-history/none")},
		"too_many":  {Name: aws.String(name), MaxResults: aws.Int32(51)},
		"bad_token": {Name: aws.String(name), NextToken: aws.String("bogus")},
	} {
		_, err := client.GetParameterHistory(ctx, &in)
		refused[label] = apiErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name()+"_refused", refused)
}

// A label names one version at a time, and that version is read by it.
func TestSSM_ParameterLabels(t *testing.T) {
	client := newSSMClient(t)
	ctx := t.Context()
	name, other := "/zz-label/param", "/zz-label/other"
	ignored := golden.WithIgnoreFields("LastModifiedDate", "ResultMetadata", "ARN")

	ssmDelete(t, client, name, other)

	put := func(name, value string) {
		t.Helper()

		if _, err := client.PutParameter(ctx, &ssm.PutParameterInput{
			Name: aws.String(name), Value: aws.String(value), Type: types.ParameterTypeString, Overwrite: aws.Bool(true),
		}); err != nil {
			t.Fatal(err)
		}
	}
	label := func(name string, version *int64, labels ...string) (*ssm.LabelParameterVersionOutput, error) {
		return client.LabelParameterVersion(ctx, &ssm.LabelParameterVersionInput{
			Name: aws.String(name), ParameterVersion: version, Labels: labels,
		})
	}
	steps := map[string]any{}
	labelled := func(step string, version *int64, labels ...string) {
		t.Helper()

		out, err := label(name, version, labels...)
		if err != nil {
			t.Fatal(err)
		}

		steps[step] = out
	}
	history := func(step string) {
		t.Helper()

		out, err := client.GetParameterHistory(ctx, &ssm.GetParameterHistoryInput{Name: aws.String(name)})
		if err != nil {
			t.Fatal(err)
		}

		steps[step] = out.Parameters
	}
	numbered := func(count int) []string {
		labels := make([]string, 0, count)
		for i := range count {
			labels = append(labels, fmt.Sprintf("n%d", i))
		}

		return labels
	}

	put(name, "one")
	put(name, "two")
	put(name, "three")
	put(other, "other")

	labelled("latest", nil, "prod")
	labelled("moved", aws.Int64(1), "prod", "old", "prod", "1st", "aws-x", "SSMx", "sp ace")
	put(name, "four")
	history("history")

	for _, reference := range []string{"prod", "old"} {
		got, err := client.GetParameter(ctx, &ssm.GetParameterInput{Name: aws.String(name + ":" + reference)})
		if err != nil {
			t.Fatal(err)
		}

		steps["read_"+reference] = got.Parameter
	}

	byLabel, err := client.GetParametersByPath(ctx, &ssm.GetParametersByPathInput{
		Path:             aws.String("/zz-label"),
		ParameterFilters: []types.ParameterStringFilter{{Key: aws.String("Label"), Values: []string{"prod"}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	steps["by_label"] = byLabel.Parameters

	unlabelled, err := client.UnlabelParameterVersion(ctx, &ssm.UnlabelParameterVersionInput{
		Name: aws.String(name), ParameterVersion: aws.Int64(1), Labels: []string{"old", "nope"},
	})
	if err != nil {
		t.Fatal(err)
	}

	steps["unlabelled"] = unlabelled

	// Version 1 holds "prod", so nine more fill it.
	labelled("full", aws.Int64(1), numbered(9)...)

	refused := map[string]map[string]string{}
	refuse := func(step, name string, version *int64, labels ...string) {
		_, err := label(name, version, labels...)
		refused[step] = apiErrorOf(t, err)
	}

	refuse("eleventh", name, aws.Int64(1), "one-more")
	refuse("no_version", name, aws.Int64(9), "prod")
	refuse("no_parameter", "/zz-label/none", nil, "prod")
	refuse("eleven_at_once", name, nil, numbered(11)...)
	refuse("long", name, nil, strings.Repeat("l", 101))

	_, err = client.UnlabelParameterVersion(ctx, &ssm.UnlabelParameterVersionInput{
		Name: aws.String(name), ParameterVersion: aws.Int64(9), Labels: []string{"prod"},
	})
	refused["unlabel_no_version"] = apiErrorOf(t, err)

	golden.New(t).Assert(t.Name()+"_refused", refused)
	history("after_refusals")
	golden.New(t, ignored).Assert(t.Name()+"_steps", steps)
}

// DescribeParameters still takes the older Filters, alone or along with
// ParameterFilters.
func TestSSM_DescribeParametersLegacyFilters(t *testing.T) {
	client := newSSMClient(t)
	ctx := t.Context()
	first, second, other := "/zz-legacy/first", "/zz-legacy/second", "/zz-legacyother"

	ssmDelete(t, client, first, second, other)

	for _, in := range []*ssm.PutParameterInput{
		{Name: aws.String(first), Type: types.ParameterTypeString},
		{Name: aws.String(second), Type: types.ParameterTypeSecureString, KeyId: aws.String("alias/zz-legacy")},
		{Name: aws.String(other), Type: types.ParameterTypeString},
	} {
		in.Value = aws.String("v")

		if _, err := client.PutParameter(ctx, in); err != nil {
			t.Fatal(err)
		}
	}

	filter := func(key types.ParametersFilterKey, values ...string) types.ParametersFilter {
		return types.ParametersFilter{Key: key, Values: values}
	}
	under := filter(types.ParametersFilterKeyName, "/zz-legacy/")
	listed := map[string]any{}

	for step, in := range map[string]*ssm.DescribeParametersInput{
		"name_prefix": {Filters: []types.ParametersFilter{under}},
		"type":        {Filters: []types.ParametersFilter{under, filter(types.ParametersFilterKeyType, "SecureString")}},
		"key":         {Filters: []types.ParametersFilter{filter(types.ParametersFilterKeyKeyId, "alias/zz-legacy")}},
		"both_kinds": {
			Filters:          []types.ParametersFilter{under},
			ParameterFilters: []types.ParameterStringFilter{ssmFilter("Type", "", "String")},
		},
	} {
		out, err := client.DescribeParameters(ctx, in)
		if err != nil {
			t.Fatal(err)
		}

		listed[step] = parameterNames(out.Parameters, func(p types.ParameterMetadata) *string { return p.Name }, out.NextToken)
	}

	for step, legacy := range map[string]types.ParametersFilter{
		"unknown_key": filter("Path", "/zz-legacy"),
		"no_values":   filter(types.ParametersFilterKeyName, []string{}...),
		"empty_value": filter(types.ParametersFilterKeyName, ""),
	} {
		_, err := client.DescribeParameters(ctx, &ssm.DescribeParametersInput{Filters: []types.ParametersFilter{legacy}})
		listed[step] = apiErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name()+"_listed", listed)
}

// Tags go on parameters that exist, and the "aws:" keys are AWS's own.
func TestSSM_TagsRefused(t *testing.T) {
	client := newSSMClient(t)
	ctx := t.Context()
	name, missing := "/zz-tags/existing", "/zz-tags/missing"
	parameter := types.ResourceTypeForTaggingParameter
	tags := []types.Tag{{Key: aws.String("env"), Value: aws.String("dev")}}
	reserved := []types.Tag{{Key: aws.String("aws:env"), Value: aws.String("dev")}}

	ssmDelete(t, client, name, missing)

	put := func(name string, tags []types.Tag) error {
		_, err := client.PutParameter(ctx, &ssm.PutParameterInput{
			Name: aws.String(name), Value: aws.String("v"), Type: types.ParameterTypeString, Tags: tags,
		})

		return err
	}

	if err := put(name, nil); err != nil {
		t.Fatal(err)
	}

	refused := map[string]map[string]string{"put_reserved_key": apiErrorOf(t, put(missing, reserved))}

	for step, target := range map[string]struct {
		resource types.ResourceTypeForTagging
		id       string
	}{
		"missing_parameter": {parameter, missing},
		"unknown_type":      {"Nonsense", name},
		"other_type":        {types.ResourceTypeForTaggingDocument, name},
	} {
		_, err := client.AddTagsToResource(ctx, &ssm.AddTagsToResourceInput{
			ResourceType: target.resource, ResourceId: aws.String(target.id), Tags: tags,
		})
		refused["add_"+step] = apiErrorOf(t, err)

		_, err = client.ListTagsForResource(ctx, &ssm.ListTagsForResourceInput{
			ResourceType: target.resource, ResourceId: aws.String(target.id),
		})
		refused["list_"+step] = apiErrorOf(t, err)

		_, err = client.RemoveTagsFromResource(ctx, &ssm.RemoveTagsFromResourceInput{
			ResourceType: target.resource, ResourceId: aws.String(target.id), TagKeys: []string{"env"},
		})
		refused["remove_"+step] = apiErrorOf(t, err)
	}

	_, err := client.AddTagsToResource(ctx, &ssm.AddTagsToResourceInput{
		ResourceType: parameter, ResourceId: aws.String(name), Tags: reserved,
	})
	refused["add_reserved_key"] = apiErrorOf(t, err)

	golden.New(t).Assert(t.Name()+"_refused", refused)
}

func TestSSM_Tags(t *testing.T) {
	client := newSSMClient(t)
	ctx := t.Context()
	name := aws.String("/zz-tags/param")
	resource := types.ResourceTypeForTaggingParameter

	ssmDelete(t, client, *name)

	put := func(in *ssm.PutParameterInput) error {
		in.Name, in.Value, in.Type = name, aws.String("v"), types.ParameterTypeString
		_, err := client.PutParameter(ctx, in)

		return err
	}
	tags := func(step string) {
		t.Helper()

		out, err := client.ListTagsForResource(ctx, &ssm.ListTagsForResourceInput{ResourceType: resource, ResourceId: name})
		if err != nil {
			t.Fatal(err)
		}

		golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_"+step, out)
	}
	tag := func(key, value string) types.Tag { return types.Tag{Key: aws.String(key), Value: aws.String(value)} }

	// Overwrite and Tags are refused together even for a new parameter.
	golden.New(t).Assert(t.Name()+"_new_with_overwrite_and_tags", apiErrorOf(t, put(&ssm.PutParameterInput{
		Overwrite: aws.Bool(true), Tags: []types.Tag{tag("env", "dev")},
	})))

	if err := put(&ssm.PutParameterInput{Tags: []types.Tag{tag("env", "dev")}}); err != nil {
		t.Fatal(err)
	}

	tags("created")

	// An existing key takes the new value.
	if _, err := client.AddTagsToResource(ctx, &ssm.AddTagsToResourceInput{
		ResourceType: resource, ResourceId: name, Tags: []types.Tag{tag("env", "prod"), tag("team", "platform")},
	}); err != nil {
		t.Fatal(err)
	}

	tags("added")

	listed, err := client.DescribeParameters(ctx, &ssm.DescribeParametersInput{
		ParameterFilters: []types.ParameterStringFilter{ssmFilter("tag:team", "", "platform")},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_filtered",
		parameterNames(listed.Parameters, func(p types.ParameterMetadata) *string { return p.Name }, listed.NextToken))

	if _, err := client.RemoveTagsFromResource(ctx, &ssm.RemoveTagsFromResourceInput{
		ResourceType: resource, ResourceId: name, TagKeys: []string{"env"},
	}); err != nil {
		t.Fatal(err)
	}

	tags("removed")

	golden.New(t).Assert(t.Name()+"_overwrite_with_tags", apiErrorOf(t, put(&ssm.PutParameterInput{
		Overwrite: aws.Bool(true), Tags: []types.Tag{tag("env", "test")},
	})))

	// An overwrite leaves the tags alone.
	if err := put(&ssm.PutParameterInput{Overwrite: aws.Bool(true)}); err != nil {
		t.Fatal(err)
	}

	tags("overwritten")

	// Tags go with their parameter, however it is deleted.
	for step, remove := range map[string]func() error{
		"deleted_one": func() error {
			_, err := client.DeleteParameter(ctx, &ssm.DeleteParameterInput{Name: name})

			return err
		},
		"deleted_many": func() error {
			_, err := client.DeleteParameters(ctx, &ssm.DeleteParametersInput{Names: []string{*name}})

			return err
		},
	} {
		if _, err := client.AddTagsToResource(ctx, &ssm.AddTagsToResourceInput{
			ResourceType: resource, ResourceId: name, Tags: []types.Tag{tag("stale", "yes")},
		}); err != nil {
			t.Fatal(err)
		}

		if err := remove(); err != nil {
			t.Fatal(err)
		}

		out, err := client.ListTagsForResource(ctx, &ssm.ListTagsForResourceInput{ResourceType: resource, ResourceId: name})
		if err == nil && len(out.TagList) != 0 {
			t.Errorf("%s: the tags of the deleted parameter are left: %d", step, len(out.TagList))
		}

		if err := put(&ssm.PutParameterInput{}); err != nil {
			t.Fatal(err)
		}
	}

	// A parameter without tags has an empty TagList rather than none.
	untagged, err := client.ListTagsForResource(ctx, &ssm.ListTagsForResourceInput{ResourceType: resource, ResourceId: name})
	if err != nil {
		t.Fatal(err)
	}

	if untagged.TagList == nil || len(untagged.TagList) != 0 {
		t.Errorf("TagList = %#v, want empty", untagged.TagList)
	}

	// AddTagsToResource adds to the tags the parameter has.
	for _, key := range []string{"first", "second"} {
		if _, err := client.AddTagsToResource(ctx, &ssm.AddTagsToResourceInput{
			ResourceType: resource, ResourceId: name, Tags: []types.Tag{tag(key, "v")},
		}); err != nil {
			t.Fatal(err)
		}
	}

	added, err := client.ListTagsForResource(ctx, &ssm.ListTagsForResourceInput{ResourceType: resource, ResourceId: name})
	if err != nil {
		t.Fatal(err)
	}

	if len(added.TagList) != 2 {
		t.Errorf("tags after adding two one at a time = %d, want 2", len(added.TagList))
	}
}

func TestSSM_PageSize(t *testing.T) {
	client := newSSMClient(t)
	ctx := t.Context()
	const path = "/page-size/"

	// One more parameter than the largest page.
	for i := range 51 {
		name := aws.String(fmt.Sprintf("%sp%02d", path, i))

		if _, err := client.PutParameter(ctx, &ssm.PutParameterInput{
			Name:      name,
			Value:     aws.String("v"),
			Type:      types.ParameterTypeString,
			Overwrite: aws.Bool(true),
		}); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteParameter(context.Background(), &ssm.DeleteParameterInput{Name: name})
		})
	}

	underPath := []types.ParameterStringFilter{
		{Key: aws.String("Name"), Option: aws.String("BeginsWith"), Values: []string{path}},
	}
	refusals := map[string]any{}

	for label, maxResults := range map[string]int32{"negative": -1, "zero": 0, "over": 51} {
		_, err := client.DescribeParameters(ctx, &ssm.DescribeParametersInput{MaxResults: aws.Int32(maxResults)})
		refusals[label+"DescribeParameters"] = pageSizeRefusalOf(t, err)
	}

	for label, maxResults := range map[string]int32{"negative": -1, "zero": 0, "over": 11} {
		_, err := client.GetParametersByPath(ctx, &ssm.GetParametersByPathInput{
			Path:       aws.String(path),
			MaxResults: aws.Int32(maxResults),
		})
		refusals[label+"GetParametersByPath"] = pageSizeRefusalOf(t, err)
	}

	described, err := client.DescribeParameters(ctx, &ssm.DescribeParametersInput{ParameterFilters: underPath})
	if err != nil {
		t.Fatal(err)
	}

	byPath, err := client.GetParametersByPath(ctx, &ssm.GetParametersByPathInput{Path: aws.String(path)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"refusals":                   refusals,
		"defaultDescribeParameters":  []any{len(described.Parameters), described.NextToken != nil},
		"defaultGetParametersByPath": []any{len(byPath.Parameters), byPath.NextToken != nil},
	})
}

// createPagingParameters creates count parameters under the path and deletes
// them when the test ends.
func createPagingParameters(t *testing.T, client *ssm.Client, path string, count int) []string {
	t.Helper()

	names := make([]string, 0, count)

	for i := range count {
		name := fmt.Sprintf("%s/p-%d", path, i)

		_, err := client.PutParameter(t.Context(), &ssm.PutParameterInput{
			Name:  aws.String(name),
			Value: aws.String("v"),
			Type:  types.ParameterTypeString,
		})
		if err != nil {
			t.Fatal(err)
		}

		names = append(names, name)

		t.Cleanup(func() {
			_, _ = client.DeleteParameter(context.Background(), &ssm.DeleteParameterInput{Name: aws.String(name)})
		})
	}

	return names
}

func TestSSM_ListPagingAfterDeletion(t *testing.T) {
	client := newSSMClient(t)

	remove := func(name string) error {
		_, err := client.DeleteParameter(t.Context(), &ssm.DeleteParameterInput{Name: aws.String(name)})

		return err
	}

	byPathNames := createPagingParameters(t, client, "/zz-paging-by-path", 5)
	byPath := readOnAfterDeletion(t, func(t *testing.T, token *string) ([]string, *string) {
		t.Helper()

		out, err := client.GetParametersByPath(t.Context(), &ssm.GetParametersByPathInput{
			Path:       aws.String("/zz-paging-by-path"),
			MaxResults: aws.Int32(1),
			NextToken:  token,
		})
		if err != nil {
			t.Fatal(err)
		}

		names := make([]string, 0, len(out.Parameters))
		for _, parameter := range out.Parameters {
			names = append(names, aws.ToString(parameter.Name))
		}

		return names, out.NextToken
	}, firstOfFollowing, byPathNames, remove)

	describedNames := createPagingParameters(t, client, "/zz-paging-described", 5)
	described := readOnAfterDeletion(t, func(t *testing.T, token *string) ([]string, *string) {
		t.Helper()

		out, err := client.DescribeParameters(t.Context(), &ssm.DescribeParametersInput{
			MaxResults: aws.Int32(1),
			NextToken:  token,
		})
		if err != nil {
			t.Fatal(err)
		}

		names := make([]string, 0, len(out.Parameters))
		for _, parameter := range out.Parameters {
			names = append(names, aws.ToString(parameter.Name))
		}

		return names, out.NextToken
	}, firstOfFollowing, describedNames, remove)

	golden.New(t).Assert(t.Name(), map[string]any{
		"getParametersByPath": byPath,
		"describeParameters":  described,
	})
}
