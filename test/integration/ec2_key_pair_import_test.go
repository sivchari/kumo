//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

// Public keys generated with ssh-keygen. The fingerprints are what the
// commands in the EC2 User Guide print: the MD5 of the DER public key for RSA,
// and the base64 encoded SHA-256 digest for ED25519.
const (
	importRSA2048 = "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQC5+7fIn+bWlOquT0t+pjUcYMrxv25kch7oh4budvfr+ORIe85H7TVVIx1BmogZHyH6L5MzefCM9WGuAH67v+ekncupciiMxRT3PWor/m4s+axIcWfI9tdq04xAXTPOMA9xamtf1QPjY2N3ExO84KNUnvAXtazjRj0pkShyDo/kEiYrqlL7e7nmyTDHycVMa7XxNGruHxE87cyhlEPOxau0YbndBVrjFYHmOq9yoqV3zlppu2nj2xJzarpyw6qO5p0qtF8Eed6mMGTsvhrdNeTq2pR8q2KqDBatL79v1Wqbv5XPt3I7i5hV1U8ySFPd0OsGpjtwloKL4BDk7b7aj207 kumo-test"

	importRSA2048Fingerprint = "eb:49:d3:32:1b:26:a7:7b:f0:dc:46:6f:da:03:83:59"

	importED25519 = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIId3+mH1jL1r2+39OMkV0NKu6w7N+EM3Lud8VjcWMW8p kumo-test"

	importED25519Fingerprint = "KwAsaKaLeUoUvHHOe84YVA30dPBmmRcw2821/9KlK+0="

	importECDSA = "ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTYAAAAIbmlzdHAyNTYAAABBBDboHZmfJP6V0f011k5YOpW3lDImvCR+IiYXgPSo/JNTe+XsrvxAhL3/nfaqI4p88KwqdXf3o/4lqVx9Nb4SoYY= kumo-test"
)

func importTestKey(t *testing.T, client *ec2.Client, input *ec2.ImportKeyPairInput) *ec2.ImportKeyPairOutput {
	t.Helper()

	out, err := client.ImportKeyPair(t.Context(), input)
	if err != nil {
		t.Fatalf("failed to import key pair: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteKeyPair(context.Background(), &ec2.DeleteKeyPairInput{KeyName: input.KeyName})
	})

	return out
}

func TestEC2_ImportKeyPair(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	rsa := importTestKey(t, client, &ec2.ImportKeyPairInput{
		KeyName:           aws.String("tf-import-rsa"),
		PublicKeyMaterial: []byte(importRSA2048),
		TagSpecifications: []types.TagSpecification{{
			ResourceType: types.ResourceTypeKeyPair,
			Tags:         []types.Tag{{Key: aws.String("Name"), Value: aws.String("tf-import-rsa")}},
		}},
	})
	golden.New(t, golden.WithIgnoreFields("KeyPairId", "ResultMetadata")).Assert(t.Name()+"_rsa", rsa)

	if aws.ToString(rsa.KeyFingerprint) != importRSA2048Fingerprint {
		t.Errorf("RSA fingerprint = %q, want %q", aws.ToString(rsa.KeyFingerprint), importRSA2048Fingerprint)
	}

	ed := importTestKey(t, client, &ec2.ImportKeyPairInput{
		KeyName:           aws.String("tf-import-ed25519"),
		PublicKeyMaterial: []byte(importED25519),
	})
	golden.New(t, golden.WithIgnoreFields("KeyPairId", "ResultMetadata")).Assert(t.Name()+"_ed25519", ed)

	if aws.ToString(ed.KeyFingerprint) != importED25519Fingerprint {
		t.Errorf("ED25519 fingerprint = %q, want %q", aws.ToString(ed.KeyFingerprint), importED25519Fingerprint)
	}

	desc, err := client.DescribeKeyPairs(ctx, &ec2.DescribeKeyPairsInput{
		KeyNames:         []string{"tf-import-rsa", "tf-import-ed25519"},
		IncludePublicKey: aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("KeyPairId", "CreateTime", "ResultMetadata")).Assert(t.Name()+"_describe", desc)

	byID, err := client.DescribeKeyPairs(ctx, &ec2.DescribeKeyPairsInput{KeyPairIds: []string{*rsa.KeyPairId}})
	if err != nil {
		t.Fatal(err)
	}

	if len(byID.KeyPairs) != 1 || aws.ToString(byID.KeyPairs[0].PublicKey) != "" {
		t.Errorf("describe by ID returned %+v, want the one pair without its public key", byID.KeyPairs)
	}

	if _, err := client.DeleteKeyPair(ctx, &ec2.DeleteKeyPairInput{KeyPairId: rsa.KeyPairId}); err != nil {
		t.Fatal(err)
	}

	_, err = client.DescribeKeyPairs(ctx, &ec2.DescribeKeyPairsInput{KeyNames: []string{"tf-import-rsa"}})
	golden.New(t).Assert(t.Name()+"_describe_deleted", asEC2APIError(t, err))
}

func TestEC2_ImportKeyPair_Errors(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	importTestKey(t, client, &ec2.ImportKeyPairInput{
		KeyName:           aws.String("tf-import-dup"),
		PublicKeyMaterial: []byte(importED25519),
	})

	cases := map[string]*ec2.ImportKeyPairInput{
		"duplicate":         {KeyName: aws.String("tf-import-dup"), PublicKeyMaterial: []byte(importRSA2048)},
		"not_a_key":         {KeyName: aws.String("tf-import-bad"), PublicKeyMaterial: []byte("not a key")},
		"ecdsa":             {KeyName: aws.String("tf-import-bad"), PublicKeyMaterial: []byte(importECDSA)},
		"two_keys":          {KeyName: aws.String("tf-import-bad"), PublicKeyMaterial: []byte(importRSA2048 + "\n" + importED25519)},
		"truncated":         {KeyName: aws.String("tf-import-bad"), PublicKeyMaterial: []byte(importRSA2048[:60])},
		"name_too_long":     {KeyName: aws.String(strings.Repeat("k", 256)), PublicKeyMaterial: []byte(importED25519)},
		"name_not_ascii":    {KeyName: aws.String("kei-é"), PublicKeyMaterial: []byte(importED25519)},
		"empty_name":        {KeyName: aws.String(""), PublicKeyMaterial: []byte(importED25519)},
		"empty_public_key":  {KeyName: aws.String("tf-import-bad"), PublicKeyMaterial: []byte{}},
		"ed25519_in_a_file": {KeyName: aws.String("tf-import-bad"), PublicKeyMaterial: []byte("---- BEGIN SSH2 PUBLIC KEY ----\n" + strings.Fields(importED25519)[1] + "\n---- END SSH2 PUBLIC KEY ----")},
	}

	for name, input := range cases {
		_, err := client.ImportKeyPair(ctx, input)
		golden.New(t).Assert(t.Name()+"_"+name, asEC2APIError(t, err))
	}
}
