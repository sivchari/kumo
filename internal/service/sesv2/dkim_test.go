package sesv2

import (
	"encoding/json"
	"slices"
	"testing"
)

// Earlier versions saved one token per identity, which would leave a client
// that creates the three records of Easy DKIM without two of them.
func TestMemoryStorage_CompletesSavedDkimTokens(t *testing.T) {
	t.Parallel()

	const saved = `{"emailIdentities":{
		"easy.example.com":{"IdentityName":"easy.example.com","DkimAttributes":{"SigningAttributesOrigin":"AWS_SES","Tokens":["first"]}},
		"external.example.com":{"IdentityName":"external.example.com","DkimAttributes":{"SigningAttributesOrigin":"EXTERNAL","Tokens":["selector"]}},
		"bare.example.com":{"IdentityName":"bare.example.com"}
	}}`

	s := NewMemoryStorage()
	if err := json.Unmarshal([]byte(saved), s); err != nil {
		t.Fatalf("Unmarshal() = %v", err)
	}

	derived := easyDkimTokens("easy.example.com")

	tests := []struct {
		identity string
		want     []string
	}{
		{identity: "easy.example.com", want: []string{"first", derived[1], derived[2]}},
		{identity: "external.example.com", want: []string{"selector"}},
	}

	for _, tt := range tests {
		identity, err := s.GetEmailIdentity(t.Context(), tt.identity)
		if err != nil {
			t.Fatalf("GetEmailIdentity(%q) = %v", tt.identity, err)
		}

		if got := identity.DkimAttributes.Tokens; !slices.Equal(got, tt.want) {
			t.Errorf("tokens of %q = %q, want %q", tt.identity, got, tt.want)
		}
	}
}
