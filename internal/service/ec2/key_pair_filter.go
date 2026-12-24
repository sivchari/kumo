package ec2

// keyPairFilters are the DescribeKeyPairs filters.
var keyPairFilters = filterTable[*KeyPair]{
	held: map[string]func(*KeyPair) []string{
		"fingerprint": func(kp *KeyPair) []string { return []string{kp.KeyFingerprint} },
		"key-name":    func(kp *KeyPair) []string { return []string{kp.KeyName} },
		"key-pair-id": func(kp *KeyPair) []string { return []string{kp.KeyPairID} },
	},
	tags: func(kp *KeyPair) []Tag { return kp.Tags },
}
