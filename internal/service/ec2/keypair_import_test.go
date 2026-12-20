package ec2

import (
	"strings"
	"testing"
)

// The keys below were generated with ssh-keygen. Their fingerprints are what
// the commands in the EC2 User Guide print for an imported key pair:
//
//	ssh-keygen -ef KEY.pub -m PEM | openssl rsa -RSAPublicKey_in -pubout -outform DER | openssl md5 -c
//
// for RSA, and the SHA256 fingerprint of ssh-keygen -l, base64 encoded with
// padding and without its "SHA256:" prefix, for ED25519.
const (
	testRSA2048 = "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQC5+7fIn+bWlOquT0t+pjUcYMrxv25kch7oh4budvfr+ORIe85H7TVVIx1BmogZHyH6L5MzefCM9WGuAH67v+ekncupciiMxRT3PWor/m4s+axIcWfI9tdq04xAXTPOMA9xamtf1QPjY2N3ExO84KNUnvAXtazjRj0pkShyDo/kEiYrqlL7e7nmyTDHycVMa7XxNGruHxE87cyhlEPOxau0YbndBVrjFYHmOq9yoqV3zlppu2nj2xJzarpyw6qO5p0qtF8Eed6mMGTsvhrdNeTq2pR8q2KqDBatL79v1Wqbv5XPt3I7i5hV1U8ySFPd0OsGpjtwloKL4BDk7b7aj207 kumo-test"

	testRSA2048Fingerprint = "eb:49:d3:32:1b:26:a7:7b:f0:dc:46:6f:da:03:83:59"

	testRSA3072 = "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABgQC5pTYtzS8AheWZKQorx48HAuwSVelD101bvRP4o2+h+ZHZEXH+cBE+hZ0wxU8W3cCfcDLxeq49GGcNwTChij9+MG2Eg5z1AjUprupXLSKCrw7k9tmQdBmeOe20vTygLxhsgovd+mTA5D/xZGoaBjCm/9vO8+/s/iFabSnEMUQuD97qp1OHDVClqLn/IV4jjMuDpzNL/ool8MgRTVOKy1CjkJS9fIEk6p6qgKcdP2MWZk8cu1i4uTyLi0jWEECsxjZT6VqnQSWEfvHxCzaRe4QqVJVX486lRHzaEGigw0Jgtm6NTcngPIxpn4vre2mL44nRJCzgpe7pQ5ONLffbwKkTyFrI54vhas4ob/TR5TR5G1twOzmjvFpmeetYA2iJbBhcSTT95NHujwiSR3xEfClIXwy/CmpzeQv++cO9pIM4s+tRJTdXxGHBR/QWb2NpciEUte6kShJ5hX4JZNSO0RAYn+rYpk8T0SpVWymrzBhIVIJxdxwNPOOqhKKM5X0D3T0= kumo-test"

	testRSA3072Fingerprint = "21:d9:4e:e0:c1:2b:61:c5:10:5a:f8:1c:01:1c:f3:67"

	testED25519 = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIId3+mH1jL1r2+39OMkV0NKu6w7N+EM3Lud8VjcWMW8p kumo-test"

	testED25519Fingerprint = "KwAsaKaLeUoUvHHOe84YVA30dPBmmRcw2821/9KlK+0="

	testECDSA = "ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTYAAAAIbmlzdHAyNTYAAABBBDboHZmfJP6V0f011k5YOpW3lDImvCR+IiYXgPSo/JNTe+XsrvxAhL3/nfaqI4p88KwqdXf3o/4lqVx9Nb4SoYY= kumo-test"

	// testRSA2048File is testRSA2048 in the RFC 4716 file format.
	testRSA2048File = `---- BEGIN SSH2 PUBLIC KEY ----
Comment: "2048-bit RSA, converted by someone@host from OpenSSH"
AAAAB3NzaC1yc2EAAAADAQABAAABAQC5+7fIn+bWlOquT0t+pjUcYMrxv25kch7oh4budv
fr+ORIe85H7TVVIx1BmogZHyH6L5MzefCM9WGuAH67v+ekncupciiMxRT3PWor/m4s+axI
cWfI9tdq04xAXTPOMA9xamtf1QPjY2N3ExO84KNUnvAXtazjRj0pkShyDo/kEiYrqlL7e7
nmyTDHycVMa7XxNGruHxE87cyhlEPOxau0YbndBVrjFYHmOq9yoqV3zlppu2nj2xJzarpy
w6qO5p0qtF8Eed6mMGTsvhrdNeTq2pR8q2KqDBatL79v1Wqbv5XPt3I7i5hV1U8ySFPd0O
sGpjtwloKL4BDk7b7aj207
---- END SSH2 PUBLIC KEY ----`
)

func TestParsePublicKeyMaterial(t *testing.T) {
	t.Parallel()

	const name = "imported"

	tests := []struct {
		name        string
		material    string
		wantType    string
		wantPrint   string
		wantInvalid bool
	}{
		{name: "rsa 2048", material: testRSA2048, wantType: keyTypeRSA, wantPrint: testRSA2048Fingerprint},
		{name: "rsa 3072 between the published lengths", material: testRSA3072, wantType: keyTypeRSA, wantPrint: testRSA3072Fingerprint},
		{name: "trailing newline is trimmed", material: testRSA2048 + "\n", wantType: keyTypeRSA, wantPrint: testRSA2048Fingerprint},
		{name: "no comment", material: strings.TrimSuffix(testRSA2048, " kumo-test"), wantType: keyTypeRSA, wantPrint: testRSA2048Fingerprint},
		{name: "rfc 4716 file", material: testRSA2048File, wantType: keyTypeRSA, wantPrint: testRSA2048Fingerprint},
		{name: "ed25519", material: testED25519, wantType: keyTypeED25519, wantPrint: testED25519Fingerprint},
		{name: "ecdsa is not importable", material: testECDSA, wantInvalid: true},
		{name: "not a key", material: "hello world", wantInvalid: true},
		{name: "empty", material: "", wantInvalid: true},
		{name: "algorithm does not match the key", material: "ssh-ed25519 " + strings.Fields(testRSA2048)[1], wantInvalid: true},
		{name: "second key after the first", material: testRSA2048 + "\n" + testED25519, wantInvalid: true},
		{name: "text before the key", material: "key:\n" + testRSA2048, wantInvalid: true},
		{name: "truncated key", material: testRSA2048[:80], wantInvalid: true},
		{name: "too long", material: testRSA2048 + strings.Repeat(" x", maxPublicKeyMaterialBytes), wantInvalid: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := parsePublicKeyMaterial([]byte(tt.material), name)
			if tt.wantInvalid {
				if errCode(err) != errCodeInvalidKeyFormat {
					t.Fatalf("error = %v, want code %s", err, errCodeInvalidKeyFormat)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if got.keyType != tt.wantType || got.fingerprint != tt.wantPrint {
				t.Errorf("key = %s %s, want %s %s", got.keyType, got.fingerprint, tt.wantType, tt.wantPrint)
			}

			wantAlgo := map[string]string{keyTypeRSA: "ssh-rsa", keyTypeED25519: "ssh-ed25519"}[tt.wantType]
			if !strings.HasPrefix(got.publicKey, wantAlgo+" ") || !strings.HasSuffix(got.publicKey, " "+name) {
				t.Errorf("publicKey = %q, want a %s key commented with %q", got.publicKey, wantAlgo, name)
			}
		})
	}
}

func TestImportKeyPair(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	store := NewMemoryStorage()

	kp, err := store.ImportKeyPair(ctx, "imported", []byte(testRSA2048), []Tag{{Key: "Purpose", Value: "imported"}})
	if err != nil {
		t.Fatal(err)
	}

	if kp.KeyFingerprint != testRSA2048Fingerprint || kp.KeyType != keyTypeRSA || kp.KeyPairID == "" {
		t.Errorf("imported key pair = %+v", kp)
	}

	described, err := store.DescribeKeyPairs(ctx, []string{"imported"}, nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(described) != 1 || described[0].KeyFingerprint != kp.KeyFingerprint || len(described[0].Tags) != 1 {
		t.Errorf("described key pair = %+v, want the imported one with its tag", described)
	}

	if _, err := store.ImportKeyPair(ctx, "imported", []byte(testED25519), nil); errCode(err) != errCodeInvalidKeyPairDup {
		t.Errorf("importing the name twice = %v, want %s", err, errCodeInvalidKeyPairDup)
	}

	if _, err := store.ImportKeyPair(ctx, strings.Repeat("k", maxKeyNameLength+1), []byte(testED25519), nil); errCode(err) != errCodeInvalidKeyPairFormat {
		t.Errorf("importing a long name = %v, want %s", err, errCodeInvalidKeyPairFormat)
	}

	if _, err := store.ImportKeyPair(ctx, "non-ascii-é", []byte(testED25519), nil); errCode(err) != errCodeInvalidKeyPairFormat {
		t.Errorf("importing a non-ASCII name = %v, want %s", err, errCodeInvalidKeyPairFormat)
	}
}
