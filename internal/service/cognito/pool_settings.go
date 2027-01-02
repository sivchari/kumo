package cognito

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
}
