package execapi

import "encoding/json"

// PolicyDocument is the IAM policy document a Lambda authorizer answers with.
// Its field names are the IAM member names.
type PolicyDocument struct {
	Version   string
	Statement []PolicyStatement
}

// PolicyStatement is a single IAM policy statement. Action and Resource may each
// be a string or an array of strings, so they are kept raw.
type PolicyStatement struct {
	Action   json.RawMessage
	Effect   string
	Resource json.RawMessage
}
