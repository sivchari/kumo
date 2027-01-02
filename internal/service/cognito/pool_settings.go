package cognito

import (
	"cmp"
	"slices"
)

// standardAttributes are the attributes that Cognito has of its own. Any other
// that a pool declares is a custom one.
var standardAttributes = []string{
	attrNameSub, attrNameFullName, "family_name", "given_name", "middle_name", "nickname", "preferred_username",
	"profile", "picture", "website", "gender", "birthdate", "zoneinfo", "locale", "updated_at", "address",
	attrNameEmail, attrNamePhoneNumber,
}

const msgRequiredCustomAttribute = "Required custom attributes are not supported currently."

// declaredAttributes returns the attributes that a request declares, named as
// Cognito names them.
func declaredAttributes(schema []SchemaAttributeOutput) []SchemaAttributeOutput {
	declared := slices.Clone(schema)

	for i := range declared {
		attribute := &declared[i]
		attribute.AttributeDataType = cmp.Or(attribute.AttributeDataType, attributeDataTypeString)

		if slices.Contains(standardAttributes, attribute.Name) {
			continue
		}

		attribute.Name = customPrefix + attribute.Name
		if attribute.DeveloperOnlyAttribute {
			attribute.Name = developerPrefix + attribute.Name
		}
	}

	return declared
}

// schemaAttributes returns the schema of the pool: the attributes of every pool
// with those it declared in their place or after them.
func (p *UserPool) schemaAttributes() []SchemaAttributeOutput {
	schema := defaultSchemaAttributes()

	for _, declared := range p.Schema {
		named := func(a SchemaAttributeOutput) bool { return a.Name == declared.Name }
		if i := slices.IndexFunc(schema, named); i >= 0 {
			schema[i] = declared

			continue
		}

		schema = append(schema, declared)
	}

	return schema
}

// The values of the DeletionProtection of a pool.
const (
	deletionProtectionActive   = "ACTIVE"
	deletionProtectionInactive = "INACTIVE"
)

// repeatMfaLocked writes into the MFA configuration of the pool whether MFA is
// on, which the pool says. The caller must hold s.mu.
func (s *MemoryStorage) repeatMfaLocked(pool *UserPool) {
	if config := s.MfaConfigs[pool.ID]; config != nil {
		// A response may still be being made from the stored configuration.
		updated := *config
		updated.MfaConfiguration = pool.MFAConfiguration
		s.MfaConfigs[pool.ID] = &updated
	}
}

// adoptEarlierMfaLocked moves into the pools whether MFA is on where their MFA
// configuration says otherwise, as earlier versions saved them after
// SetUserPoolMfaConfig. The caller must hold s.mu.
func (s *MemoryStorage) adoptEarlierMfaLocked() {
	for poolID, config := range s.MfaConfigs {
		if pool := s.UserPools[poolID]; pool != nil && config != nil && config.MfaConfiguration != "" {
			pool.MFAConfiguration = config.MfaConfiguration
		}
	}
}

// configure replaces the settings of the pool with those of a request.
func (p *UserPool) configure(settings *UserPoolSettings) {
	p.Policies, p.EmailConfiguration = nil, nil

	if settings.Policies != nil && settings.Policies.PasswordPolicy != nil {
		policy := PasswordPolicy(*settings.Policies.PasswordPolicy)
		p.Policies = &UserPoolPolicies{PasswordPolicy: &policy}
	}

	if settings.EmailConfiguration != nil {
		email := EmailConfiguration(*settings.EmailConfiguration)
		p.EmailConfiguration = &email
	}

	p.LambdaConfig = convertLambdaConfigInputToLambdaConfig(settings.LambdaConfig)
	p.AdminCreateUserConfig = convertAdminCreateUserConfigInput(settings.AdminCreateUserConfig)
	p.AutoVerifiedAttrs = settings.AutoVerifiedAttributes
	p.MFAConfiguration = settings.MfaConfiguration
	p.Tags = settings.UserPoolTags
	p.DeletionProtection = settings.DeletionProtection
}
