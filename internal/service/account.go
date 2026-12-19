package service

// DefaultAccountID is the AWS account ID the emulator reports for every
// service.
//
// STS GetCallerIdentity and the ARNs built by each service must agree on it, so
// services reference this constant instead of declaring their own.
const DefaultAccountID = "000000000000"
