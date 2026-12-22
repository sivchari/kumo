package budgets

import (
	"fmt"
	"math"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/sivchari/kumo/internal/service"
)

// Error codes returned by the AWS Budgets API.
const (
	errAccessDenied          = "AccessDeniedException"
	errCreationLimitExceeded = "CreationLimitExceededException"
	errDuplicateRecord       = "DuplicateRecordException"
	errInternal              = "InternalErrorException"
	errInvalidNextToken      = "InvalidNextTokenException"
	errInvalidParameter      = "InvalidParameterException"
	errNotFound              = "NotFoundException"
	errResourceLocked        = "ResourceLockedException"
	errServiceQuotaExceeded  = "ServiceQuotaExceededException"
	errUnknownOperation      = "UnknownOperationException"
)

// Budget types.
const (
	budgetTypeCost          = "COST"
	budgetTypeUsage         = "USAGE"
	budgetTypeRIUtilization = "RI_UTILIZATION"
	budgetTypeRICoverage    = "RI_COVERAGE"
	budgetTypeSPUtilization = "SAVINGS_PLANS_UTILIZATION"
	budgetTypeSPCoverage    = "SAVINGS_PLANS_COVERAGE"
)

// Time units.
const (
	timeUnitDaily     = "DAILY"
	timeUnitWeekly    = "WEEKLY"
	timeUnitMonthly   = "MONTHLY"
	timeUnitQuarterly = "QUARTERLY"
	timeUnitAnnually  = "ANNUALLY"
	timeUnitCustom    = "CUSTOM"
)

// Notification and subscriber enums.
const (
	notificationTypeActual     = "ACTUAL"
	notificationTypeForecasted = "FORECASTED"

	comparisonGreaterThan = "GREATER_THAN"
	comparisonLessThan    = "LESS_THAN"
	comparisonEqualTo     = "EQUAL_TO"

	thresholdTypePercentage    = "PERCENTAGE"
	thresholdTypeAbsoluteValue = "ABSOLUTE_VALUE"

	notificationStateOK = "OK"

	subscriptionTypeSNS   = "SNS"
	subscriptionTypeEmail = "EMAIL"
)

// Budget action enums.
const (
	actionTypeIAM          = "APPLY_IAM_POLICY"
	actionTypeSCP          = "APPLY_SCP_POLICY"
	actionTypeSSM          = "RUN_SSM_DOCUMENTS"
	actionTypeBlockService = "BLOCK_SERVICE"

	approvalModelAutomatic = "AUTOMATIC"
	approvalModelManual    = "MANUAL"

	blockedServiceBedrock = "BEDROCK"

	actionSubTypeStopEC2 = "STOP_EC2_INSTANCES"
	actionSubTypeStopRDS = "STOP_RDS_INSTANCES"
)

// Auto-adjust, spend attribution and dimension enums.
const (
	autoAdjustHistorical = "HISTORICAL"
	autoAdjustForecast   = "FORECAST"

	spendAttributionIdentityCenterUser = "IDENTITY_CENTER_USER"
	spendAttributionIAMPrincipal       = "IAM_PRINCIPAL"

	limitDimensionType = "DIMENSION"

	limitStatusWithin = "WITHIN_LIMIT"
)

// Limits documented by the AWS Budgets API and its quotas.
const (
	maxBudgetNameLength   = 100
	maxBudgetsPerAccount  = 20000
	maxNotificationValue  = 15000000000000
	maxSubscribers        = 11
	maxEmailSubscribers   = 10
	maxSNSSubscribers     = 1
	maxNotifications      = 10
	maxActionsPerBudget   = 10
	maxActionsPerAccount  = 100
	maxDefinitionEntities = 100
	maxTags               = 200
	maxTagKeyLength       = 128
	maxTagValueLength     = 256
	maxMetrics            = 1
	maxFilterMetrics      = 10
	maxMonthlyPlanned     = 12
	maxQuarterlyPlanned   = 4
	maxSingleSpendIDs     = 20
	minBillingViewLength  = 20
	maxBillingViewLength  = 2048

	// reservedTagPrefix is the key prefix reserved for AWS-generated tags.
	reservedTagPrefix = "aws:"

	// actionPathSegment separates the budget name from the action ID in an
	// action ARN and is therefore forbidden inside budget names.
	actionPathSegment = "/action/"

	// utilizationLimit is the only budget limit RI and Savings Plans
	// budgets accept.
	utilizationLimit = 100.0

	// utilizationUnit is the unit of RI and Savings Plans budgets.
	utilizationUnit = "PERCENTAGE"

	// defaultCostUnit is the unit used for a budget that carries no limit.
	defaultCostUnit = "USD"

	// zeroAmount is the spend of an account that has no cost data.
	zeroAmount = "0.0"
)

var (
	amountPattern  = regexp.MustCompile(`^(\d*\.)?\d+$`)
	accountPattern = regexp.MustCompile(`^\d{12}$`)
	actionIDRegexp = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)
	roleARNPattern = regexp.MustCompile(`^arn:aws(-eusc|-cn|-us-gov|-iso|-iso-[a-z])?:iam::(\d{12}):role(/[\x21-\x7F]+/|/)[\w+=,.@-]+$`)
	policyARNRegex = regexp.MustCompile(`^arn:aws(-eusc|-cn|-us-gov|-iso|-iso-[a-z])?:iam::(\d{12}|aws):policy(/[\x21-\x7F]+/|/)[\w+=,.@-]+$`)
	iamNamePattern = regexp.MustCompile(`^([\x21-\x7F]+/)?[\w+=,.@-]+$`)
	scpPolicyRegex = regexp.MustCompile(`^p-[0-9a-zA-Z_]{8,128}$`)
	targetIDRegexp = regexp.MustCompile(`^(ou-[0-9a-z]{4,32}-[a-z0-9]{8,32}|\d{12})$`)
	regionPattern  = regexp.MustCompile(`^\w{2,4}-\w+(-\w+)?-\d$`)
	instanceIDExpr = regexp.MustCompile(`^i-(\w{8}|\w{17})$|^[a-zA-Z]([\w-]{0,61}\w)?$`)
	snsTopicARN    = regexp.MustCompile(`^arn:aws[a-z-]*:sns:[a-z0-9-]+:\d{12}:[A-Za-z0-9_-]{1,256}$`)
	billingViewARN = regexp.MustCompile(`^arn:aws[a-z-]*:billing::\d{12}:billingview/[a-zA-Z0-9/:_+=.\-@]{0,75}[a-zA-Z0-9]$`)
	scriptContent  = regexp.MustCompile(`(?i)<script>.*</script>`)
)

var (
	budgetTypes = setOf(budgetTypeCost, budgetTypeUsage, budgetTypeRIUtilization,
		budgetTypeRICoverage, budgetTypeSPUtilization, budgetTypeSPCoverage)
	timeUnits = setOf(timeUnitDaily, timeUnitWeekly, timeUnitMonthly,
		timeUnitQuarterly, timeUnitAnnually, timeUnitCustom)
	notificationTypes = setOf(notificationTypeActual, notificationTypeForecasted)
	comparisons       = setOf(comparisonGreaterThan, comparisonLessThan, comparisonEqualTo)
	thresholdTypes    = setOf(thresholdTypePercentage, thresholdTypeAbsoluteValue)
	subscriptionTypes = setOf(subscriptionTypeSNS, subscriptionTypeEmail)
	actionTypes       = setOf(actionTypeIAM, actionTypeSCP, actionTypeSSM, actionTypeBlockService)
	approvalModels    = setOf(approvalModelAutomatic, approvalModelManual)
	ssmSubTypes       = setOf(actionSubTypeStopEC2, actionSubTypeStopRDS)
	autoAdjustTypes   = setOf(autoAdjustHistorical, autoAdjustForecast)
	spendAttributions = setOf(spendAttributionIdentityCenterUser, spendAttributionIAMPrincipal)
	metrics           = setOf("BlendedCost", "UnblendedCost", "AmortizedCost", "NetUnblendedCost",
		"NetAmortizedCost", "UsageQuantity", "NormalizedUsageAmount", "Hours",
		"PublicOnDemandCost", "EstimatedContractedCost")
)

// adjustmentPeriodLimits is the maximum BudgetAdjustmentPeriod per time unit.
var adjustmentPeriodLimits = map[string]int32{
	timeUnitDaily:     60,
	timeUnitMonthly:   12,
	timeUnitQuarterly: 4,
	timeUnitAnnually:  1,
}

func setOf(values ...string) map[string]struct{} {
	set := make(map[string]struct{}, len(values))
	for _, v := range values {
		set[v] = struct{}{}
	}

	return set
}

func newError(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

func invalidParameter(format string, args ...any) *Error {
	return newError(errInvalidParameter, format, args...)
}

// checkEnum reports an InvalidParameterException unless value is in allowed.
func checkEnum(field, value string, allowed map[string]struct{}) *Error {
	if _, ok := allowed[value]; !ok {
		return invalidParameter("%s %q is not a valid value", field, value)
	}

	return nil
}

func checkEnums(field string, values []string, allowed map[string]struct{}) *Error {
	for _, v := range values {
		if err := checkEnum(field, v, allowed); err != nil {
			return err
		}
	}

	return nil
}

// validateAccountID checks that the request targets the emulated account.
func validateAccountID(accountID string) *Error {
	if !accountPattern.MatchString(accountID) {
		return invalidParameter("AccountId %q must be a 12-digit account ID", accountID)
	}

	if accountID != service.AccountID() {
		return newError(errAccessDenied, "You are not authorized to use this operation with the given parameters.")
	}

	return nil
}

func validateBudgetName(name string) *Error {
	n := utf8.RuneCountInString(name)
	if n < 1 || n > maxBudgetNameLength {
		return invalidParameter("BudgetName must be between 1 and %d characters", maxBudgetNameLength)
	}

	if strings.ContainsAny(name, `:\`) || strings.Contains(name, actionPathSegment) {
		return invalidParameter(`BudgetName must not contain ":" or "\" or the substring "/action/"`)
	}

	if scriptContent.MatchString(name) {
		return invalidParameter("BudgetName contains disallowed content")
	}

	return nil
}

func validateActionID(id string) *Error {
	if !actionIDRegexp.MatchString(id) {
		return invalidParameter("ActionId %q is not a valid action ID", id)
	}

	return nil
}

func validateSpend(field string, s *Spend) *Error {
	if !amountPattern.MatchString(s.Amount) {
		return invalidParameter("%s Amount %q must be a non-negative decimal number", field, s.Amount)
	}

	if s.Unit == "" {
		return invalidParameter("%s Unit must not be empty", field)
	}

	return nil
}

// validateBudget checks the caller-supplied parts of a budget.
func validateBudget(b *Budget) *Error {
	if b == nil {
		return invalidParameter("Budget is required")
	}

	if err := validateBudgetName(b.BudgetName); err != nil {
		return err
	}

	if err := checkEnum("BudgetType", b.BudgetType, budgetTypes); err != nil {
		return err
	}

	if err := checkEnum("TimeUnit", b.TimeUnit, timeUnits); err != nil {
		return err
	}

	if err := validateBudgetLimits(b); err != nil {
		return err
	}

	if err := validateBudgetTimePeriod(b); err != nil {
		return err
	}

	if err := validateBudgetFilters(b); err != nil {
		return err
	}

	return validateBudgetDimensions(b)
}

// validateBudgetFilters checks the filter and metric selections of a budget:
// AWS accepts FilterExpression with Metrics or CostFilters with CostTypes, but
// no mix of the two sets.
func validateBudgetFilters(b *Budget) *Error {
	current := b.FilterExpression != nil || len(b.Metrics) > 0
	deprecated := len(b.CostFilters) > 0 || b.CostTypes != nil

	if current && deprecated {
		return invalidParameter("FilterExpression and Metrics cannot be combined with CostFilters and CostTypes")
	}

	if b.BillingViewArn != "" {
		if n := len(b.BillingViewArn); n < minBillingViewLength || n > maxBillingViewLength || !billingViewARN.MatchString(b.BillingViewArn) {
			return invalidParameter("BillingViewArn %q is not a valid billing view ARN", b.BillingViewArn)
		}
	}

	if b.FilterExpression == nil {
		return nil
	}

	return validateExpression(b.FilterExpression)
}

func isUtilizationType(budgetType string) bool {
	switch budgetType {
	case budgetTypeRIUtilization, budgetTypeRICoverage, budgetTypeSPUtilization, budgetTypeSPCoverage:
		return true
	default:
		return false
	}
}

func validateBudgetLimits(b *Budget) *Error {
	if isUtilizationType(b.BudgetType) {
		return validateUtilizationLimits(b)
	}

	sources := 0
	if b.BudgetLimit != nil {
		sources++
	}

	if len(b.PlannedBudgetLimits) > 0 {
		sources++
	}

	if b.AutoAdjustData != nil {
		sources++
	}

	switch sources {
	case 0:
		return invalidParameter("BudgetLimit, PlannedBudgetLimits or AutoAdjustData is required for %s budgets", b.BudgetType)
	case 1:
	default:
		return invalidParameter("Only one of BudgetLimit, PlannedBudgetLimits and AutoAdjustData can be specified")
	}

	if b.BudgetLimit != nil {
		return validateSpend("BudgetLimit", b.BudgetLimit)
	}

	if b.AutoAdjustData != nil {
		return validateAutoAdjust(b)
	}

	return validatePlannedLimits(b)
}

func validateUtilizationLimits(b *Budget) *Error {
	if len(b.PlannedBudgetLimits) > 0 || b.AutoAdjustData != nil {
		return invalidParameter("PlannedBudgetLimits and AutoAdjustData are not supported for %s budgets", b.BudgetType)
	}

	if b.BudgetLimit == nil {
		return nil
	}

	if err := validateSpend("BudgetLimit", b.BudgetLimit); err != nil {
		return err
	}

	amount, ok := parseAmount(b.BudgetLimit.Amount)
	if !ok || math.Abs(amount-utilizationLimit) > 0 || b.BudgetLimit.Unit != utilizationUnit {
		return invalidParameter("BudgetLimit of %s budgets must be %v %s", b.BudgetType, utilizationLimit, utilizationUnit)
	}

	return nil
}

func validatePlannedLimits(b *Budget) *Error {
	var limit int

	switch b.TimeUnit {
	case timeUnitMonthly:
		limit = maxMonthlyPlanned
	case timeUnitQuarterly:
		limit = maxQuarterlyPlanned
	default:
		return invalidParameter("PlannedBudgetLimits is supported for MONTHLY and QUARTERLY budgets only")
	}

	if len(b.PlannedBudgetLimits) > limit {
		return invalidParameter("PlannedBudgetLimits of a %s budget must have at most %d entries", b.TimeUnit, limit)
	}

	for key, spend := range b.PlannedBudgetLimits {
		if _, ok := parseEpochKey(key); !ok {
			return invalidParameter("PlannedBudgetLimits key %q must be a period start in epoch seconds", key)
		}

		if err := validateSpend("PlannedBudgetLimits", &spend); err != nil {
			return err
		}
	}

	return nil
}

func validateAutoAdjust(b *Budget) *Error {
	data := b.AutoAdjustData
	if err := checkEnum("AutoAdjustType", data.AutoAdjustType, autoAdjustTypes); err != nil {
		return err
	}

	if data.AutoAdjustType == autoAdjustForecast {
		if data.HistoricalOptions != nil {
			return invalidParameter("HistoricalOptions is only valid for %s auto-adjust budgets", autoAdjustHistorical)
		}

		return nil
	}

	if data.HistoricalOptions == nil || data.HistoricalOptions.BudgetAdjustmentPeriod == nil {
		return invalidParameter("HistoricalOptions.BudgetAdjustmentPeriod is required for %s auto-adjust budgets", autoAdjustHistorical)
	}

	limit, ok := adjustmentPeriodLimits[b.TimeUnit]
	period := *data.HistoricalOptions.BudgetAdjustmentPeriod

	if !ok {
		return invalidParameter("Auto-adjust is not supported for %s budgets", b.TimeUnit)
	}

	if period < 1 || period > limit {
		return invalidParameter("BudgetAdjustmentPeriod of a %s budget must be between 1 and %d", b.TimeUnit, limit)
	}

	return nil
}

func validateBudgetTimePeriod(b *Budget) *Error {
	tp := b.TimePeriod
	if tp == nil {
		tp = &TimePeriod{}
	}

	if b.TimeUnit == timeUnitCustom && (tp.Start == nil || tp.End == nil) {
		return invalidParameter("TimePeriod Start and End are required for CUSTOM budgets")
	}

	if tp.End != nil && *tp.End > epochSeconds(defaultEndTime()) {
		return invalidParameter("TimePeriod End must be before %s", defaultEndTime().Format("01/02/2006 15:04 MST"))
	}

	if tp.Start != nil && tp.End != nil && *tp.Start >= *tp.End {
		return invalidParameter("TimePeriod Start must be before End")
	}

	return nil
}

// validateFilterMetrics checks the optional Metrics filter of a list request.
func validateFilterMetrics(values []string) *Error {
	if values != nil && (len(values) < 1 || len(values) > maxFilterMetrics) {
		return invalidParameter("Metrics must contain between 1 and %d entries", maxFilterMetrics)
	}

	return checkEnums("Metrics", values, metrics)
}

func validateBudgetDimensions(b *Budget) *Error {
	if len(b.Metrics) > maxMetrics {
		return invalidParameter("At most %d Metrics value can be specified", maxMetrics)
	}

	if err := checkEnums("Metrics", b.Metrics, metrics); err != nil {
		return err
	}

	if err := checkEnums("SpendAttributions", b.SpendAttributions, spendAttributions); err != nil {
		return err
	}

	if len(b.SpendAttributions) > 1 {
		return invalidParameter("At most one SpendAttributions value can be specified")
	}

	if len(b.BudgetLimitDimensions) > 1 {
		return invalidParameter("At most one BudgetLimitDimensions entry can be specified")
	}

	for _, d := range b.BudgetLimitDimensions {
		if d.Type != limitDimensionType {
			return invalidParameter("BudgetLimitDimensions Type %q must be %s", d.Type, limitDimensionType)
		}

		if len(b.SpendAttributions) == 0 || d.Key != b.SpendAttributions[0] {
			return invalidParameter("BudgetLimitDimensions Key must be the same value as SpendAttributions")
		}
	}

	return nil
}

// validateNotification checks the identifying fields of a notification.
func validateNotification(n *Notification) *Error {
	if n == nil {
		return invalidParameter("Notification is required")
	}

	if err := checkEnum("NotificationType", n.NotificationType, notificationTypes); err != nil {
		return err
	}

	if err := checkEnum("ComparisonOperator", n.ComparisonOperator, comparisons); err != nil {
		return err
	}

	if n.Threshold == nil {
		return invalidParameter("Notification Threshold is required")
	}

	if math.IsNaN(*n.Threshold) || *n.Threshold < 0 || *n.Threshold > maxNotificationValue {
		return invalidParameter("Notification Threshold must be between 0 and %d", int64(maxNotificationValue))
	}

	if n.ThresholdType != "" {
		return checkEnum("ThresholdType", n.ThresholdType, thresholdTypes)
	}

	return nil
}

// normalizeNotification fills the defaults AWS reports for a notification.
func normalizeNotification(n *Notification) Notification {
	out := *n
	if out.ThresholdType == "" {
		out.ThresholdType = thresholdTypePercentage
	}

	// The state and alarm count are evaluated by the service, and without
	// cost data no notification is ever in alarm.
	out.NotificationState = notificationStateOK
	out.InAlarmCount = nil

	return out
}

// sameNotification reports whether two notifications have the same identity.
func sameNotification(a, b *Notification) bool {
	x, y := normalizeNotification(a), normalizeNotification(b)

	return x.NotificationType == y.NotificationType &&
		x.ComparisonOperator == y.ComparisonOperator &&
		x.ThresholdType == y.ThresholdType &&
		*x.Threshold == *y.Threshold
}

func validateSubscriber(s *Subscriber) *Error {
	if s == nil {
		return invalidParameter("Subscriber is required")
	}

	if err := checkEnum("SubscriptionType", s.SubscriptionType, subscriptionTypes); err != nil {
		return err
	}

	if s.Address == "" || strings.ContainsAny(s.Address, "\r\n") {
		return invalidParameter("Subscriber Address must not be empty or contain line breaks")
	}

	if s.SubscriptionType == subscriptionTypeSNS && !snsTopicARN.MatchString(s.Address) {
		return invalidParameter("Subscriber Address %q is not a valid SNS topic ARN", s.Address)
	}

	if s.SubscriptionType == subscriptionTypeEmail {
		parsed, err := mail.ParseAddress(s.Address)
		if err != nil || parsed.Address != s.Address {
			return invalidParameter("Subscriber Address %q is not a valid email address", s.Address)
		}
	}

	return nil
}

// validateSubscribers checks a notification's subscriber list: 1 to 11
// entries with at most one SNS topic and ten email addresses.
func validateSubscribers(subs []Subscriber) *Error {
	if len(subs) < 1 || len(subs) > maxSubscribers {
		return invalidParameter("Subscribers must contain between 1 and %d entries", maxSubscribers)
	}

	for i := range subs {
		if err := validateSubscriber(&subs[i]); err != nil {
			return err
		}
	}

	if overSubscribed(subs) {
		return invalidParameter("A notification can have one SNS subscriber and up to %d email subscribers", maxEmailSubscribers)
	}

	return nil
}

// overSubscribed reports whether subs exceeds the per-type subscriber limits
// or contains the same subscriber twice.
func overSubscribed(subs []Subscriber) bool {
	counts := map[string]int{}
	seen := map[Subscriber]struct{}{}

	for _, s := range subs {
		counts[s.SubscriptionType]++
		seen[s] = struct{}{}
	}

	return counts[subscriptionTypeSNS] > maxSNSSubscribers ||
		counts[subscriptionTypeEmail] > maxEmailSubscribers ||
		len(seen) != len(subs)
}

// validateNotificationsWithSubscribers checks the notifications of CreateBudget.
func validateNotificationsWithSubscribers(nws []NotificationWithSubscribers) *Error {
	if len(nws) > maxNotifications {
		return invalidParameter("A budget can have at most %d notifications", maxNotifications)
	}

	for i := range nws {
		if err := validateNotification(nws[i].Notification); err != nil {
			return err
		}

		if err := validateSubscribers(nws[i].Subscribers); err != nil {
			return err
		}

		for j := range i {
			if sameNotification(nws[i].Notification, nws[j].Notification) {
				return newError(errDuplicateRecord, "The notification already exists")
			}
		}
	}

	return nil
}

// validateTags checks a tag list supplied with a create or tag request.
func validateTags(tags []ResourceTag) *Error {
	if len(tags) > maxTags {
		return invalidParameter("At most %d tags can be specified", maxTags)
	}

	seen := make(map[string]struct{}, len(tags))

	for _, t := range tags {
		if err := validateTag(t); err != nil {
			return err
		}

		if _, dup := seen[t.Key]; dup {
			return invalidParameter("Tag key %q is specified more than once", t.Key)
		}

		seen[t.Key] = struct{}{}
	}

	return nil
}

func validateTag(t ResourceTag) *Error {
	if err := validateTagKey(t.Key); err != nil {
		return err
	}

	if utf8.RuneCountInString(t.Value) > maxTagValueLength {
		return invalidParameter("Tag value must be at most %d characters", maxTagValueLength)
	}

	if strings.HasPrefix(strings.ToLower(t.Key), reservedTagPrefix) {
		return invalidParameter("Tag key %q uses the reserved prefix %q", t.Key, reservedTagPrefix)
	}

	return nil
}

func validateTagKey(key string) *Error {
	if n := utf8.RuneCountInString(key); n < 1 || n > maxTagKeyLength {
		return invalidParameter("Tag key must be between 1 and %d characters", maxTagKeyLength)
	}

	return nil
}

// validateMaxResults checks an optional MaxResults and returns the effective
// page size.
func validateMaxResults(maxResults *int32, defaultSize, upper int32) (int, *Error) {
	if maxResults == nil {
		return int(defaultSize), nil
	}

	if *maxResults < 1 || *maxResults > upper {
		return 0, invalidParameter("MaxResults must be between 1 and %d", upper)
	}

	return int(*maxResults), nil
}

// parseAmount parses a Spend amount.
func parseAmount(s string) (float64, bool) {
	v, err := strconv.ParseFloat(s, 64)

	return v, err == nil
}
