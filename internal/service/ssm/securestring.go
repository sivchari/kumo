package ssm

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
)

// opaqueValue is what a read without decryption answers for a SecureString: a
// blob that names the KMS key of the version and differs between versions.
//
// AWS answers the ciphertext of the value. kumo derives the blob from nothing
// secret instead, so the value cannot be recovered or guessed from it.
func (p *Parameter) opaqueValue() string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%d\x00%d", p.ARN, p.Version, p.LastModifiedDate.UnixNano()))

	return base64.StdEncoding.EncodeToString(append([]byte(p.keyID()+"\x00"), sum[:]...))
}
