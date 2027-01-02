package cognito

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
