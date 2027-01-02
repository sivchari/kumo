//go:build integration

package integration

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
	"github.com/sivchari/golden"
)

func newSecretsManagerClient(t *testing.T) *secretsmanager.Client {
	t.Helper()

	return secretsmanager.NewFromConfig(awsConfig(t), func(o *secretsmanager.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// smValue reads the value the input selects.
func smValue(t *testing.T, client *secretsmanager.Client, in *secretsmanager.GetSecretValueInput) *secretsmanager.GetSecretValueOutput {
	t.Helper()

	out, err := client.GetSecretValue(t.Context(), in)
	if err != nil {
		t.Fatalf("GetSecretValue(%s): %v", aws.ToString(in.SecretId), err)
	}

	return out
}

func TestSecretsManager_SecretValue(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-secret-value"

	// A value comes back byte for byte, quotes and markup included.
	const first = `{"password":"p\"ss<&>é"}`

	created, err := client.CreateSecret(ctx, &secretsmanager.CreateSecretInput{
		Name: aws.String(name), SecretString: aws.String(first),
	})
	if err != nil {
		t.Fatal(err)
	}

	smCleanup(t, client, name)

	// The name, the ARN and the ARN without its random suffix read the same.
	arn := aws.ToString(created.ARN)
	if suffix := arn[strings.LastIndex(arn, name)+len(name):]; len(suffix) != 7 || suffix[0] != '-' {
		t.Errorf("ARN = %s, want the name followed by a hyphen and 6 characters", arn)
	}

	for _, id := range []string{name, arn, arn[:strings.LastIndex(arn, "-secret-value-")] + "-secret-value"} {
		got := smValue(t, client, &secretsmanager.GetSecretValueInput{SecretId: aws.String(id)})

		if aws.ToString(got.SecretString) != first || aws.ToString(got.ARN) != arn || aws.ToString(got.Name) != name {
			t.Errorf("GetSecretValue(%s) = %q of %s (%s), want %q", id, aws.ToString(got.SecretString), aws.ToString(got.Name), aws.ToString(got.ARN), first)
		}

		if aws.ToString(got.VersionId) != aws.ToString(created.VersionId) || got.CreatedDate == nil {
			t.Errorf("version = %s created %v, want %s", aws.ToString(got.VersionId), got.CreatedDate, aws.ToString(created.VersionId))
		}

		golden.New(t).Assert(t.Name()+"_stages", got.VersionStages)
	}

	binary := []byte{0x00, 0xff, 0x10}

	put, err := client.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{SecretId: aws.String(name), SecretBinary: binary})
	if err != nil {
		t.Fatal(err)
	}

	got := smValue(t, client, &secretsmanager.GetSecretValueInput{SecretId: aws.String(name)})
	if string(got.SecretBinary) != string(binary) || got.SecretString != nil || aws.ToString(got.VersionId) != aws.ToString(put.VersionId) {
		t.Errorf("value after put = %v / %v (%s), want the binary of %s", got.SecretBinary, got.SecretString, aws.ToString(got.VersionId), aws.ToString(put.VersionId))
	}

	previous := smValue(t, client, &secretsmanager.GetSecretValueInput{SecretId: aws.String(name), VersionStage: aws.String("AWSPREVIOUS")})
	if aws.ToString(previous.SecretString) != first {
		t.Errorf("AWSPREVIOUS = %q, want %q", aws.ToString(previous.SecretString), first)
	}

	updated, err := client.UpdateSecret(ctx, &secretsmanager.UpdateSecretInput{SecretId: aws.String(name), SecretString: aws.String("three")})
	if err != nil {
		t.Fatal(err)
	}

	got = smValue(t, client, &secretsmanager.GetSecretValueInput{SecretId: aws.String(name)})
	if aws.ToString(got.SecretString) != "three" || aws.ToString(got.VersionId) != aws.ToString(updated.VersionId) {
		t.Errorf("value after update = %q (%s), want three (%s)", aws.ToString(got.SecretString), aws.ToString(got.VersionId), aws.ToString(updated.VersionId))
	}

	// A binary value is taken by UpdateSecret and CreateSecret too.
	if _, err := client.UpdateSecret(ctx, &secretsmanager.UpdateSecretInput{SecretId: aws.String(name), SecretBinary: binary}); err != nil {
		t.Fatal(err)
	}

	const binaryName = "sm-secret-value-binary"

	if _, err := client.CreateSecret(ctx, &secretsmanager.CreateSecretInput{Name: aws.String(binaryName), SecretBinary: binary}); err != nil {
		t.Fatal(err)
	}

	smCleanup(t, client, binaryName)

	for _, id := range []string{name, binaryName} {
		if got := smValue(t, client, &secretsmanager.GetSecretValueInput{SecretId: aws.String(id)}); string(got.SecretBinary) != string(binary) {
			t.Errorf("%s holds %v, want %v", id, got.SecretBinary, binary)
		}
	}
}

// TestSecretsManager_Metadata reads back what DescribeSecret and ListSecrets
// report about a secret.
func TestSecretsManager_Metadata(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-metadata"

	if _, err := client.CreateSecret(ctx, &secretsmanager.CreateSecretInput{
		Name:         aws.String(name),
		SecretString: aws.String("value"),
		Description:  aws.String("first"),
		KmsKeyId:     aws.String("alias/first"),
		Tags:         []types.Tag{{Key: aws.String("env"), Value: aws.String("dev")}},
	}); err != nil {
		t.Fatal(err)
	}

	smCleanup(t, client, name)

	describe := func() *secretsmanager.DescribeSecretOutput {
		out, err := client.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{SecretId: aws.String(name)})
		if err != nil {
			t.Fatal(err)
		}

		return out
	}
	ignored := golden.WithIgnoreFields(
		"ARN", "CreatedDate", "LastChangedDate", "LastAccessedDate", "VersionIdsToStages", "SecretVersionsToStages", "ResultMetadata",
	)

	before := describe()
	golden.New(t, ignored).Assert(t.Name()+"_created", before)

	versions, err := client.ListSecretVersionIds(ctx, &secretsmanager.ListSecretVersionIdsInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	if len(versions.Versions) != 1 || !slices.Equal(versions.Versions[0].KmsKeyIds, []string{"alias/first"}) {
		t.Errorf("versions = %+v, want one encrypted with alias/first", versions.Versions)
	}

	// Dates are reported in milliseconds.
	time.Sleep(10 * time.Millisecond)

	if _, err := client.UpdateSecret(ctx, &secretsmanager.UpdateSecretInput{
		SecretId: aws.String(name), Description: aws.String("second"), KmsKeyId: aws.String("alias/second"),
	}); err != nil {
		t.Fatal(err)
	}

	smValue(t, client, &secretsmanager.GetSecretValueInput{SecretId: aws.String(name)})

	after := describe()
	golden.New(t, ignored).Assert(t.Name()+"_updated", after)

	if after.LastChangedDate == nil || !after.LastChangedDate.After(*before.LastChangedDate) || after.LastAccessedDate == nil {
		t.Errorf("LastChangedDate %v then %v, LastAccessedDate %v", before.LastChangedDate, after.LastChangedDate, after.LastAccessedDate)
	}

	listed, err := client.ListSecrets(ctx, &secretsmanager.ListSecretsInput{
		Filters: []types.Filter{{Key: types.FilterNameStringTypeName, Values: []string{name}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignored).Assert(t.Name()+"_listed", listed.SecretList)

	for _, entry := range listed.SecretList {
		if entry.CreatedDate == nil || entry.LastChangedDate == nil || entry.LastAccessedDate == nil || len(entry.SecretVersionsToStages) != 1 {
			t.Errorf("list entry lacks dates or versions: %+v", entry)
		}
	}

	for source, created := range map[string]*time.Time{"DescribeSecret": after.CreatedDate, "ListSecrets": listed.SecretList[0].CreatedDate} {
		if created == nil || time.Since(*created).Abs() > time.Minute {
			t.Errorf("%s: CreatedDate = %v, want now", source, created)
		}
	}

	// A new value moves LastChangedDate. The version that loses its last label
	// drops out of VersionIdsToStages.
	time.Sleep(10 * time.Millisecond)
	smPutValue(t, client, name, "second value")
	smPutValue(t, client, name, "third value")

	if put := describe(); !put.LastChangedDate.After(*after.LastChangedDate) || len(put.VersionIdsToStages) != 2 {
		t.Errorf("after two puts: LastChangedDate %v then %v, versions %v",
			after.LastChangedDate, put.LastChangedDate, put.VersionIdsToStages)
	}

	// An UpdateSecret that names neither keeps the description and the KMS key,
	// which new versions are encrypted with.
	if _, err := client.UpdateSecret(ctx, &secretsmanager.UpdateSecretInput{SecretId: aws.String(name), SecretString: aws.String("fourth value")}); err != nil {
		t.Fatal(err)
	}

	if kept := describe(); aws.ToString(kept.Description) != "second" || aws.ToString(kept.KmsKeyId) != "alias/second" {
		t.Errorf("after an update of the value: description %q, KMS key %q", aws.ToString(kept.Description), aws.ToString(kept.KmsKeyId))
	}

	smValue(t, client, &secretsmanager.GetSecretValueInput{SecretId: aws.String(name)})

	latest, err := client.ListSecretVersionIds(ctx, &secretsmanager.ListSecretVersionIdsInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	for _, v := range latest.Versions {
		current := slices.Contains(v.VersionStages, "AWSCURRENT")
		if !slices.Equal(v.KmsKeyIds, []string{"alias/second"}) || (current && v.LastAccessedDate == nil) {
			t.Errorf("version %v: KMS keys %v, last accessed %v", v.VersionStages, v.KmsKeyIds, v.LastAccessedDate)
		}

		// GetSecretValue dates the version, not the secret.
		got := smValue(t, client, &secretsmanager.GetSecretValueInput{SecretId: aws.String(name), VersionId: v.VersionId})
		if got.CreatedDate == nil || !got.CreatedDate.Equal(*v.CreatedDate) {
			t.Errorf("version %v: CreatedDate %v, listed as %v", v.VersionStages, got.CreatedDate, v.CreatedDate)
		}
	}
}

// A partial ARN, one without the random suffix, names a secret only in its own
// region and account.
func TestSecretsManager_PartialARN(t *testing.T) {
	client := newSecretsManagerClient(t)
	// Without a hyphen, a partial ARN cannot pass for a full one.
	name := "smpartialarn"
	smCreateSecret(t, client, name, "value")

	outcomes := map[string]any{}

	for label, prefix := range map[string]string{
		"own":             "arn:aws:secretsmanager:us-east-1:000000000000:secret:",
		"another_region":  "arn:aws:secretsmanager:eu-west-1:000000000000:secret:",
		"another_account": "arn:aws:secretsmanager:us-east-1:111111111111:secret:",
	} {
		out, err := client.GetSecretValue(t.Context(), &secretsmanager.GetSecretValueInput{SecretId: aws.String(prefix + name)})
		if err != nil {
			outcomes[label] = smErrorOf(t, err)

			continue
		}

		outcomes[label] = aws.ToString(out.SecretString)
	}

	golden.New(t).Assert(t.Name()+"_outcomes", outcomes)
}

func TestSecretsManager_GetRandomPassword(t *testing.T) {
	client := newSecretsManagerClient(t)

	const punct = "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~"

	password := func(in *secretsmanager.GetRandomPasswordInput) string {
		out, err := client.GetRandomPassword(t.Context(), in)
		if err != nil {
			t.Fatal(err)
		}

		return aws.ToString(out.RandomPassword)
	}

	if got := password(&secretsmanager.GetRandomPasswordInput{}); len(got) != 32 {
		t.Errorf("default length = %d, want 32", len(got))
	}

	long := aws.Int64(200)
	without := "abcdefghijklmnopqrstuvwxyz"[1:]

	tests := []struct {
		name  string
		input secretsmanager.GetRandomPasswordInput
		only  func(rune) bool
	}{
		{"no upper case", secretsmanager.GetRandomPasswordInput{ExcludeUppercase: aws.Bool(true)}, func(r rune) bool { return !unicode.IsUpper(r) && r != ' ' }},
		{"no lower case", secretsmanager.GetRandomPasswordInput{ExcludeLowercase: aws.Bool(true)}, func(r rune) bool { return !unicode.IsLower(r) }},
		{"no numbers", secretsmanager.GetRandomPasswordInput{ExcludeNumbers: aws.Bool(true)}, func(r rune) bool { return !unicode.IsDigit(r) }},
		{"no punctuation", secretsmanager.GetRandomPasswordInput{ExcludePunctuation: aws.Bool(true)}, func(r rune) bool { return !strings.ContainsRune(punct, r) }},
		{"excluded characters", secretsmanager.GetRandomPasswordInput{ExcludeCharacters: aws.String("aeiouAEIOU")}, func(r rune) bool { return !strings.ContainsRune("aeiouAEIOU", r) }},
		// A type with nothing left is not one of those each password needs.
		{"every digit excluded", secretsmanager.GetRandomPasswordInput{ExcludeCharacters: aws.String("0123456789")}, func(r rune) bool { return !unicode.IsDigit(r) }},
		{"only punctuation", secretsmanager.GetRandomPasswordInput{
			ExcludeUppercase: aws.Bool(true), ExcludeLowercase: aws.Bool(true), ExcludeNumbers: aws.Bool(true),
		}, func(r rune) bool { return strings.ContainsRune(punct, r) }},
	}

	for _, tt := range tests {
		tt.input.PasswordLength = long

		got := password(&tt.input)
		if len(got) != 200 || strings.IndexFunc(got, func(r rune) bool { return !tt.only(r) }) >= 0 {
			t.Errorf("%s: %q", tt.name, got)
		}
	}

	// Every mark of the set turns up in a password this long.
	marks := password(&secretsmanager.GetRandomPasswordInput{
		PasswordLength: aws.Int64(4096), ExcludeUppercase: aws.Bool(true), ExcludeLowercase: aws.Bool(true), ExcludeNumbers: aws.Bool(true),
	})
	for _, mark := range punct {
		if !strings.ContainsRune(marks, mark) {
			t.Errorf("no %q in 4096 punctuation characters", mark)
		}
	}

	// With one letter left, a password this long holds the space it may hold.
	spaced := secretsmanager.GetRandomPasswordInput{
		PasswordLength: long, IncludeSpace: aws.Bool(true), ExcludeCharacters: aws.String(without),
		ExcludeUppercase: aws.Bool(true), ExcludeNumbers: aws.Bool(true), ExcludePunctuation: aws.Bool(true),
	}
	if got := password(&spaced); !strings.Contains(got, " ") || strings.Trim(got, "a ") != "" {
		t.Errorf("with IncludeSpace: %q", got)
	}

	spaced.ExcludeCharacters = aws.String(without + " ")
	if got := password(&spaced); strings.Trim(got, "a") != "" {
		t.Errorf("with the space excluded: %q", got)
	}

	// One password of one character per type, several times: chance alone
	// would miss a type in most of them.
	for range 20 {
		got := password(&secretsmanager.GetRandomPasswordInput{PasswordLength: aws.Int64(4)})

		for _, has := range []func(rune) bool{unicode.IsUpper, unicode.IsLower, unicode.IsDigit, func(r rune) bool { return strings.ContainsRune(punct, r) }} {
			if strings.IndexFunc(got, has) < 0 {
				t.Fatalf("password %q lacks a type", got)
			}
		}
	}

	if got := password(&secretsmanager.GetRandomPasswordInput{PasswordLength: aws.Int64(1), RequireEachIncludedType: aws.Bool(false)}); len(got) != 1 {
		t.Errorf("password of one character = %q", got)
	}

	refused := map[string]*secretsmanager.GetRandomPasswordInput{
		"shorter_than_its_types": {PasswordLength: aws.Int64(3)},
		"length_zero":            {PasswordLength: aws.Int64(0), RequireEachIncludedType: aws.Bool(false)},
		"too_long":               {PasswordLength: aws.Int64(4097)},
		"too_many_excluded":      {ExcludeCharacters: aws.String(strings.Repeat("x", 4097))},
		"every_type_excluded": {
			ExcludeUppercase: aws.Bool(true), ExcludeLowercase: aws.Bool(true), ExcludeNumbers: aws.Bool(true),
			ExcludePunctuation: aws.Bool(true), IncludeSpace: aws.Bool(true),
		},
	}

	for label, input := range refused {
		_, err := client.GetRandomPassword(context.Background(), input)
		golden.New(t).Assert(t.Name()+"_"+label, smErrorOf(t, err))
	}
}
