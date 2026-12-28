package lambda

import "cmp"

// The values Lambda returns for the settings a function was not given.
const (
	defaultEphemeralStorageMB = 512
	tracingPassThrough        = "PassThrough"
	logFormatText             = "Text"
	logFormatJSON             = "JSON"
	defaultLogLevel           = "INFO"
	defaultLogGroupPrefix     = "/aws/lambda/"
	snapStartNone             = "None"
	snapStartPublished        = "PublishedVersions"
	snapStartOn               = "On"
	snapStartOff              = "Off"
)

// update replaces the settings present in req. An empty value replaces too,
// which is how a setting is removed.
func (s *FunctionSettings) update(req *FunctionSettings) {
	if req.Layers != nil {
		s.Layers = req.Layers
	}

	if req.FileSystemConfigs != nil {
		s.FileSystemConfigs = req.FileSystemConfigs
	}

	s.VPCConfig = cmp.Or(req.VPCConfig, s.VPCConfig)
	s.TracingConfig = cmp.Or(req.TracingConfig, s.TracingConfig)
	s.DeadLetterConfig = cmp.Or(req.DeadLetterConfig, s.DeadLetterConfig)
	s.EphemeralStorage = cmp.Or(req.EphemeralStorage, s.EphemeralStorage)
	s.LoggingConfig = cmp.Or(req.LoggingConfig, s.LoggingConfig)
	s.ImageConfig = cmp.Or(req.ImageConfig, s.ImageConfig)
	s.KMSKeyARN = cmp.Or(req.KMSKeyARN, s.KMSKeyARN)
	s.SnapStart = cmp.Or(req.SnapStart, s.SnapStart)
}

// settingsResponse returns the settings of fn as Lambda reports them.
func settingsResponse(fn *Function) FunctionSettingsResponse {
	out := FunctionSettingsResponse{
		TracingConfig:    TracingConfig{Mode: tracingPassThrough},
		EphemeralStorage: EphemeralStorage{Size: defaultEphemeralStorageMB},
		LoggingConfig:    loggingResponse(fn),
		SnapStart:        snapStartResponseOf(fn),
	}

	for _, arn := range fn.Layers {
		out.Layers = append(out.Layers, Layer{Arn: arn})
	}

	out.FileSystemConfigs = fn.FileSystemConfigs
	out.VPCConfig = vpcResponse(fn.VPCConfig)

	if c := fn.TracingConfig; c != nil && c.Mode != "" {
		out.TracingConfig = *c
	}

	if c := fn.EphemeralStorage; c != nil && c.Size != 0 {
		out.EphemeralStorage = *c
	}

	if c := fn.DeadLetterConfig; c != nil && c.TargetARN != "" {
		out.DeadLetterConfig = c
	}

	if c := fn.ImageConfig; c != nil && (len(c.Command) > 0 || len(c.EntryPoint) > 0 || c.WorkingDirectory != "") {
		out.ImageConfigResponse = &ImageConfigResponse{ImageConfig: c}
	}

	if fn.KMSKeyARN != nil {
		out.KMSKeyARN = *fn.KMSKeyARN
	}

	return out
}

// vpcResponse returns config as Lambda reports it, with no VpcId: kumo does not
// look up the subnets.
func vpcResponse(config *VPCConfig) *VPCConfigResponse {
	if config == nil {
		return nil
	}

	return &VPCConfigResponse{
		SubnetIDs:               append([]string{}, config.SubnetIDs...),
		SecurityGroupIDs:        append([]string{}, config.SecurityGroupIDs...),
		IPv6AllowedForDualStack: config.IPv6AllowedForDualStack != nil && *config.IPv6AllowedForDualStack,
	}
}

// loggingResponse returns the logging configuration in effect for fn. Levels
// default only for the JSON format, the one that filters by them.
// https://docs.aws.amazon.com/lambda/latest/dg/monitoring-cloudwatchlogs-logformat.html
func loggingResponse(fn *Function) LoggingConfig {
	var out LoggingConfig
	if fn.LoggingConfig != nil {
		out = *fn.LoggingConfig
	}

	format := logFormatText
	// Functions of Managed Instances always log in JSON.
	if fn.CapacityProviderConfig != nil {
		format = logFormatJSON
	}

	out.LogFormat = cmp.Or(out.LogFormat, format)
	out.LogGroup = cmp.Or(out.LogGroup, defaultLogGroupPrefix+fn.FunctionName)

	if out.LogFormat == logFormatJSON {
		out.ApplicationLogLevel = cmp.Or(out.ApplicationLogLevel, defaultLogLevel)
		out.SystemLogLevel = cmp.Or(out.SystemLogLevel, defaultLogLevel)
	}

	return out
}

// snapStartResponseOf returns the SnapStart setting of fn. Only a published
// version is optimized.
func snapStartResponseOf(fn *Function) SnapStartResponse {
	out := SnapStartResponse{ApplyOn: snapStartNone, OptimizationStatus: snapStartOff}
	if fn.SnapStart != nil {
		out.ApplyOn = cmp.Or(fn.SnapStart.ApplyOn, snapStartNone)
	}

	if out.ApplyOn == snapStartPublished && fn.Version != latestVersion {
		out.OptimizationStatus = snapStartOn
	}

	return out
}
