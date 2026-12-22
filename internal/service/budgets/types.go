package budgets

import "github.com/sivchari/kumo/internal/service"

// Error is an AWS Budgets error carrying an error code and message.
type Error = service.CodedError

// Spend is an amount of cost or usage with its unit.
type Spend struct {
	Amount string `json:"Amount"`
	Unit   string `json:"Unit"`
}

// TimePeriod is a period of time as epoch seconds.
type TimePeriod struct {
	Start *float64 `json:"Start,omitempty"`
	End   *float64 `json:"End,omitempty"`
}

// CalculatedSpend is the actual and forecasted spend of a budget.
type CalculatedSpend struct {
	ActualSpend     *Spend `json:"ActualSpend,omitempty"`
	ForecastedSpend *Spend `json:"ForecastedSpend,omitempty"`
}

// CostTypes selects the kinds of cost a COST budget includes.
type CostTypes struct {
	IncludeCredit            *bool `json:"IncludeCredit,omitempty"`
	IncludeDiscount          *bool `json:"IncludeDiscount,omitempty"`
	IncludeOtherSubscription *bool `json:"IncludeOtherSubscription,omitempty"`
	IncludeRecurring         *bool `json:"IncludeRecurring,omitempty"`
	IncludeRefund            *bool `json:"IncludeRefund,omitempty"`
	IncludeSubscription      *bool `json:"IncludeSubscription,omitempty"`
	IncludeSupport           *bool `json:"IncludeSupport,omitempty"`
	IncludeTax               *bool `json:"IncludeTax,omitempty"`
	IncludeUpfront           *bool `json:"IncludeUpfront,omitempty"`
	UseAmortized             *bool `json:"UseAmortized,omitempty"`
	UseBlended               *bool `json:"UseBlended,omitempty"`
}

// HistoricalOptions describes the history an auto-adjusting budget uses.
type HistoricalOptions struct {
	BudgetAdjustmentPeriod   *int32 `json:"BudgetAdjustmentPeriod,omitempty"`
	LookBackAvailablePeriods *int32 `json:"LookBackAvailablePeriods,omitempty"`
}

// AutoAdjustData holds the parameters of an auto-adjusting budget.
type AutoAdjustData struct {
	AutoAdjustType     string             `json:"AutoAdjustType"`
	HistoricalOptions  *HistoricalOptions `json:"HistoricalOptions,omitempty"`
	LastAutoAdjustTime *float64           `json:"LastAutoAdjustTime,omitempty"`
}

// BudgetLimitDimension is a dimension a budget limit applies to separately.
type BudgetLimitDimension struct {
	Key  string `json:"Key,omitempty"`
	Type string `json:"Type,omitempty"`
}

// GroupDefinition is how the spend of a budget is grouped.
type GroupDefinition struct {
	Key  string `json:"Key,omitempty"`
	Type string `json:"Type,omitempty"`
}

// HealthStatus is the operational state of a billing view derived resource.
type HealthStatus struct {
	LastUpdatedTime *float64 `json:"LastUpdatedTime,omitempty"`
	Status          string   `json:"Status,omitempty"`
	StatusReason    string   `json:"StatusReason,omitempty"`
}

// SpendSummary is the read-only spend summary of the current budget period.
type SpendSummary struct {
	LastUpdatedTime     *float64 `json:"LastUpdatedTime,omitempty"`
	LimitsReached       *int32   `json:"LimitsReached,omitempty"`
	PrincipalsWithSpend *int32   `json:"PrincipalsWithSpend,omitempty"`
	TotalSpend          *Spend   `json:"TotalSpend,omitempty"`
}

// ExpressionDimensionValues filters on a dimension.
type ExpressionDimensionValues struct {
	Key          string   `json:"Key,omitempty"`
	MatchOptions []string `json:"MatchOptions,omitempty"`
	Values       []string `json:"Values,omitempty"`
}

// CostCategoryValues filters on a cost category.
type CostCategoryValues struct {
	Key          string   `json:"Key,omitempty"`
	MatchOptions []string `json:"MatchOptions,omitempty"`
	Values       []string `json:"Values,omitempty"`
}

// TagValues filters on a cost allocation tag.
type TagValues struct {
	Key          string   `json:"Key,omitempty"`
	MatchOptions []string `json:"MatchOptions,omitempty"`
	Values       []string `json:"Values,omitempty"`
}

// IdentityCenterAttributeValues filters on IAM Identity Center user attributes.
type IdentityCenterAttributeValues struct {
	Key          string   `json:"Key,omitempty"`
	MatchOptions []string `json:"MatchOptions,omitempty"`
	Values       []string `json:"Values,omitempty"`
}

// ProductAttributeValues filters on product attributes.
type ProductAttributeValues struct {
	Key          string   `json:"Key,omitempty"`
	MatchOptions []string `json:"MatchOptions,omitempty"`
	Values       []string `json:"Values,omitempty"`
}

// Expression is a budget filter expression.
type Expression struct {
	And                      []Expression                   `json:"And,omitempty"`
	CostCategories           *CostCategoryValues            `json:"CostCategories,omitempty"`
	Dimensions               *ExpressionDimensionValues     `json:"Dimensions,omitempty"`
	IdentityCenterAttributes *IdentityCenterAttributeValues `json:"IdentityCenterAttributes,omitempty"`
	Not                      *Expression                    `json:"Not,omitempty"`
	Or                       []Expression                   `json:"Or,omitempty"`
	ProductAttributes        *ProductAttributeValues        `json:"ProductAttributes,omitempty"`
	Tags                     *TagValues                     `json:"Tags,omitempty"`
}

// Budget is an AWS Budgets budget.
type Budget struct {
	AutoAdjustData        *AutoAdjustData        `json:"AutoAdjustData,omitempty"`
	BillingViewArn        string                 `json:"BillingViewArn,omitempty"`
	BudgetLimit           *Spend                 `json:"BudgetLimit,omitempty"`
	BudgetLimitDimensions []BudgetLimitDimension `json:"BudgetLimitDimensions,omitempty"`
	BudgetName            string                 `json:"BudgetName"`
	BudgetType            string                 `json:"BudgetType"`
	CalculatedSpend       *CalculatedSpend       `json:"CalculatedSpend,omitempty"`
	CostFilters           map[string][]string    `json:"CostFilters,omitempty"`
	CostTypes             *CostTypes             `json:"CostTypes,omitempty"`
	FilterExpression      *Expression            `json:"FilterExpression,omitempty"`
	HealthStatus          *HealthStatus          `json:"HealthStatus,omitempty"`
	LastUpdatedTime       *float64               `json:"LastUpdatedTime,omitempty"`
	Metrics               []string               `json:"Metrics,omitempty"`
	PlannedBudgetLimits   map[string]Spend       `json:"PlannedBudgetLimits,omitempty"`
	SpendAttributions     []string               `json:"SpendAttributions,omitempty"`
	SpendSummary          *SpendSummary          `json:"SpendSummary,omitempty"`
	TimePeriod            *TimePeriod            `json:"TimePeriod,omitempty"`
	TimeUnit              string                 `json:"TimeUnit"`
}

// Notification is a budget notification.
type Notification struct {
	ComparisonOperator string   `json:"ComparisonOperator,omitempty"`
	InAlarmCount       *int32   `json:"InAlarmCount,omitempty"`
	NotificationState  string   `json:"NotificationState,omitempty"`
	NotificationType   string   `json:"NotificationType,omitempty"`
	Threshold          *float64 `json:"Threshold,omitempty"`
	ThresholdType      string   `json:"ThresholdType,omitempty"`
}

// Subscriber is a recipient of budget notifications.
type Subscriber struct {
	Address          string `json:"Address,omitempty"`
	SubscriptionType string `json:"SubscriptionType,omitempty"`
}

// NotificationWithSubscribers is a notification with its subscribers.
type NotificationWithSubscribers struct {
	Notification *Notification `json:"Notification,omitempty"`
	Subscribers  []Subscriber  `json:"Subscribers,omitempty"`
}

// BudgetNotificationsForAccount is a budget name with its notifications.
type BudgetNotificationsForAccount struct {
	BudgetName    string         `json:"BudgetName"`
	Notifications []Notification `json:"Notifications"`
}

// ResourceTag is a tag on a budget or budget action.
type ResourceTag struct {
	Key   string `json:"Key"`
	Value string `json:"Value"`
}

// ActionThreshold is the trigger threshold of a budget action.
type ActionThreshold struct {
	ActionThresholdType  string   `json:"ActionThresholdType,omitempty"`
	ActionThresholdValue *float64 `json:"ActionThresholdValue,omitempty"`
}

// IamActionDefinition is the definition of an APPLY_IAM_POLICY action.
type IamActionDefinition struct {
	Groups    []string `json:"Groups,omitempty"`
	PolicyArn string   `json:"PolicyArn,omitempty"`
	Roles     []string `json:"Roles,omitempty"`
	Users     []string `json:"Users,omitempty"`
}

// ScpActionDefinition is the definition of an APPLY_SCP_POLICY action.
type ScpActionDefinition struct {
	PolicyID  string   `json:"PolicyId,omitempty"`
	TargetIDs []string `json:"TargetIds,omitempty"`
}

// SsmActionDefinition is the definition of a RUN_SSM_DOCUMENTS action.
type SsmActionDefinition struct {
	ActionSubType string   `json:"ActionSubType,omitempty"`
	InstanceIDs   []string `json:"InstanceIds,omitempty"`
	Region        string   `json:"Region,omitempty"`
}

// BlockServiceActionDefinition is the definition of a BLOCK_SERVICE action.
type BlockServiceActionDefinition struct {
	Service string `json:"Service,omitempty"`
}

// Definition holds the type-specific parameters of a budget action.
type Definition struct {
	BlockServiceActionDefinition *BlockServiceActionDefinition `json:"BlockServiceActionDefinition,omitempty"`
	IamActionDefinition          *IamActionDefinition          `json:"IamActionDefinition,omitempty"`
	ScpActionDefinition          *ScpActionDefinition          `json:"ScpActionDefinition,omitempty"`
	SsmActionDefinition          *SsmActionDefinition          `json:"SsmActionDefinition,omitempty"`
}

// Action is a budget action.
type Action struct {
	ActionID         string           `json:"ActionId"`
	ActionThreshold  *ActionThreshold `json:"ActionThreshold,omitempty"`
	ActionType       string           `json:"ActionType"`
	ApprovalModel    string           `json:"ApprovalModel"`
	BudgetName       string           `json:"BudgetName"`
	Definition       *Definition      `json:"Definition,omitempty"`
	ExecutionRoleArn string           `json:"ExecutionRoleArn"`
	NotificationType string           `json:"NotificationType"`
	Status           string           `json:"Status"`
	Subscribers      []Subscriber     `json:"Subscribers"`
}

// ActionHistoryDetails describes the event of an action history entry.
type ActionHistoryDetails struct {
	Action  *Action `json:"Action,omitempty"`
	Message string  `json:"Message"`
}

// ActionHistory is one entry of a budget action's history.
type ActionHistory struct {
	ActionHistoryDetails *ActionHistoryDetails `json:"ActionHistoryDetails,omitempty"`
	EventType            string                `json:"EventType"`
	Status               string                `json:"Status"`
	Timestamp            float64               `json:"Timestamp"`
}

// BudgetedAndActualAmounts compares the budgeted and actual amount of a period.
type BudgetedAndActualAmounts struct {
	ActualAmount   *Spend      `json:"ActualAmount,omitempty"`
	BudgetedAmount *Spend      `json:"BudgetedAmount,omitempty"`
	TimePeriod     *TimePeriod `json:"TimePeriod,omitempty"`
}

// BudgetPerformanceHistory is the history of a budget over past periods.
type BudgetPerformanceHistory struct {
	BillingViewArn               string                     `json:"BillingViewArn,omitempty"`
	BudgetName                   string                     `json:"BudgetName"`
	BudgetType                   string                     `json:"BudgetType"`
	BudgetedAndActualAmountsList []BudgetedAndActualAmounts `json:"BudgetedAndActualAmountsList"`
	CostFilters                  map[string][]string        `json:"CostFilters,omitempty"`
	CostTypes                    *CostTypes                 `json:"CostTypes,omitempty"`
	FilterExpression             *Expression                `json:"FilterExpression,omitempty"`
	Metrics                      []string                   `json:"Metrics,omitempty"`
	TimeUnit                     string                     `json:"TimeUnit"`
}

// SpendGroup is one row of a budget's spend for the current period.
type SpendGroup struct {
	Keys          []string `json:"Keys"`
	LastUsageTime *float64 `json:"LastUsageTime,omitempty"`
	LimitStatus   string   `json:"LimitStatus,omitempty"`
	Spend         *Spend   `json:"Spend,omitempty"`
}

// SpendPrincipal is a principal whose spend is queried.
type SpendPrincipal struct {
	ID   string `json:"Id,omitempty"`
	Type string `json:"Type,omitempty"`
}

// PerBudgetSpendItem is a principal's spend in one budget.
type PerBudgetSpendItem struct {
	BudgetLimit           *Spend                 `json:"BudgetLimit,omitempty"`
	BudgetLimitDimensions []BudgetLimitDimension `json:"BudgetLimitDimensions,omitempty"`
	BudgetName            string                 `json:"BudgetName,omitempty"`
	Keys                  []string               `json:"Keys,omitempty"`
	LastUpdatedTime       *float64               `json:"LastUpdatedTime,omitempty"`
	LastUsageTime         *float64               `json:"LastUsageTime,omitempty"`
	LimitStatus           string                 `json:"LimitStatus,omitempty"`
	Spend                 *Spend                 `json:"Spend,omitempty"`
	TimePeriod            *TimePeriod            `json:"TimePeriod,omitempty"`
}

// CreateBudgetRequest is the request of CreateBudget.
type CreateBudgetRequest struct {
	AccountID                    string                        `json:"AccountId"`
	Budget                       *Budget                       `json:"Budget"`
	NotificationsWithSubscribers []NotificationWithSubscribers `json:"NotificationsWithSubscribers,omitempty"`
	ResourceTags                 []ResourceTag                 `json:"ResourceTags,omitempty"`
}

// UpdateBudgetRequest is the request of UpdateBudget.
type UpdateBudgetRequest struct {
	AccountID string  `json:"AccountId"`
	NewBudget *Budget `json:"NewBudget"`
}

// DeleteBudgetRequest is the request of DeleteBudget.
type DeleteBudgetRequest struct {
	AccountID  string `json:"AccountId"`
	BudgetName string `json:"BudgetName"`
}

// DescribeBudgetRequest is the request of DescribeBudget.
type DescribeBudgetRequest struct {
	AccountID            string `json:"AccountId"`
	BudgetName           string `json:"BudgetName"`
	ShowFilterExpression *bool  `json:"ShowFilterExpression,omitempty"`
}

// DescribeBudgetResponse is the response of DescribeBudget.
type DescribeBudgetResponse struct {
	Budget *Budget `json:"Budget"`
}

// DescribeBudgetsRequest is the request of DescribeBudgets.
type DescribeBudgetsRequest struct {
	AccountID            string   `json:"AccountId"`
	MaxResults           *int32   `json:"MaxResults,omitempty"`
	Metrics              []string `json:"Metrics,omitempty"`
	NextToken            string   `json:"NextToken,omitempty"`
	ShowFilterExpression *bool    `json:"ShowFilterExpression,omitempty"`
}

// DescribeBudgetsResponse is the response of DescribeBudgets.
type DescribeBudgetsResponse struct {
	Budgets   []Budget `json:"Budgets"`
	NextToken string   `json:"NextToken,omitempty"`
}

// DescribeBudgetPerformanceHistoryRequest is the request of DescribeBudgetPerformanceHistory.
type DescribeBudgetPerformanceHistoryRequest struct {
	AccountID  string      `json:"AccountId"`
	BudgetName string      `json:"BudgetName"`
	MaxResults *int32      `json:"MaxResults,omitempty"`
	NextToken  string      `json:"NextToken,omitempty"`
	TimePeriod *TimePeriod `json:"TimePeriod,omitempty"`
}

// DescribeBudgetPerformanceHistoryResponse is the response of DescribeBudgetPerformanceHistory.
type DescribeBudgetPerformanceHistoryResponse struct {
	BudgetPerformanceHistory *BudgetPerformanceHistory `json:"BudgetPerformanceHistory"`
	NextToken                string                    `json:"NextToken,omitempty"`
}

// DescribeBudgetSpendRequest is the request of DescribeBudgetSpend.
type DescribeBudgetSpendRequest struct {
	AccountID        string            `json:"AccountId"`
	BudgetName       string            `json:"BudgetName"`
	FilterExpression *Expression       `json:"FilterExpression,omitempty"`
	GroupBy          []GroupDefinition `json:"GroupBy,omitempty"`
	MaxResults       *int32            `json:"MaxResults,omitempty"`
	NextToken        string            `json:"NextToken,omitempty"`
}

// DescribeBudgetSpendResponse is the response of DescribeBudgetSpend.
type DescribeBudgetSpendResponse struct {
	BudgetLimit           *Spend                 `json:"BudgetLimit,omitempty"`
	BudgetLimitDimensions []BudgetLimitDimension `json:"BudgetLimitDimensions,omitempty"`
	GroupDefinitions      []GroupDefinition      `json:"GroupDefinitions,omitempty"`
	LastUpdatedTime       *float64               `json:"LastUpdatedTime,omitempty"`
	NextToken             string                 `json:"NextToken,omitempty"`
	SpendByGroup          []SpendGroup           `json:"SpendByGroup"`
	TimePeriod            *TimePeriod            `json:"TimePeriod,omitempty"`
}

// DescribeBudgetSpendForPrincipalRequest is the request of DescribeBudgetSpendForPrincipal.
type DescribeBudgetSpendForPrincipalRequest struct {
	AccountID  string          `json:"AccountId"`
	MaxResults *int32          `json:"MaxResults,omitempty"`
	NextToken  string          `json:"NextToken,omitempty"`
	Principal  *SpendPrincipal `json:"Principal"`
}

// DescribeBudgetSpendForPrincipalResponse is the response of DescribeBudgetSpendForPrincipal.
type DescribeBudgetSpendForPrincipalResponse struct {
	NextToken     string               `json:"NextToken,omitempty"`
	SpendByBudget []PerBudgetSpendItem `json:"SpendByBudget"`
}

// DescribeBudgetNotificationsForAccountRequest is the request of DescribeBudgetNotificationsForAccount.
type DescribeBudgetNotificationsForAccountRequest struct {
	AccountID  string   `json:"AccountId"`
	MaxResults *int32   `json:"MaxResults,omitempty"`
	Metrics    []string `json:"Metrics,omitempty"`
	NextToken  string   `json:"NextToken,omitempty"`
}

// DescribeBudgetNotificationsForAccountResponse is the response of DescribeBudgetNotificationsForAccount.
type DescribeBudgetNotificationsForAccountResponse struct {
	BudgetNotificationsForAccount []BudgetNotificationsForAccount `json:"BudgetNotificationsForAccount"`
	NextToken                     string                          `json:"NextToken,omitempty"`
}

// CreateNotificationRequest is the request of CreateNotification.
type CreateNotificationRequest struct {
	AccountID    string        `json:"AccountId"`
	BudgetName   string        `json:"BudgetName"`
	Notification *Notification `json:"Notification"`
	Subscribers  []Subscriber  `json:"Subscribers"`
}

// UpdateNotificationRequest is the request of UpdateNotification.
type UpdateNotificationRequest struct {
	AccountID       string        `json:"AccountId"`
	BudgetName      string        `json:"BudgetName"`
	NewNotification *Notification `json:"NewNotification"`
	OldNotification *Notification `json:"OldNotification"`
}

// DeleteNotificationRequest is the request of DeleteNotification.
type DeleteNotificationRequest struct {
	AccountID    string        `json:"AccountId"`
	BudgetName   string        `json:"BudgetName"`
	Notification *Notification `json:"Notification"`
}

// DescribeNotificationsForBudgetRequest is the request of DescribeNotificationsForBudget.
type DescribeNotificationsForBudgetRequest struct {
	AccountID  string `json:"AccountId"`
	BudgetName string `json:"BudgetName"`
	MaxResults *int32 `json:"MaxResults,omitempty"`
	NextToken  string `json:"NextToken,omitempty"`
}

// DescribeNotificationsForBudgetResponse is the response of DescribeNotificationsForBudget.
type DescribeNotificationsForBudgetResponse struct {
	NextToken     string         `json:"NextToken,omitempty"`
	Notifications []Notification `json:"Notifications"`
}

// CreateSubscriberRequest is the request of CreateSubscriber.
type CreateSubscriberRequest struct {
	AccountID    string        `json:"AccountId"`
	BudgetName   string        `json:"BudgetName"`
	Notification *Notification `json:"Notification"`
	Subscriber   *Subscriber   `json:"Subscriber"`
}

// UpdateSubscriberRequest is the request of UpdateSubscriber.
type UpdateSubscriberRequest struct {
	AccountID     string        `json:"AccountId"`
	BudgetName    string        `json:"BudgetName"`
	NewSubscriber *Subscriber   `json:"NewSubscriber"`
	Notification  *Notification `json:"Notification"`
	OldSubscriber *Subscriber   `json:"OldSubscriber"`
}

// DeleteSubscriberRequest is the request of DeleteSubscriber.
type DeleteSubscriberRequest struct {
	AccountID    string        `json:"AccountId"`
	BudgetName   string        `json:"BudgetName"`
	Notification *Notification `json:"Notification"`
	Subscriber   *Subscriber   `json:"Subscriber"`
}

// DescribeSubscribersForNotificationRequest is the request of DescribeSubscribersForNotification.
type DescribeSubscribersForNotificationRequest struct {
	AccountID    string        `json:"AccountId"`
	BudgetName   string        `json:"BudgetName"`
	MaxResults   *int32        `json:"MaxResults,omitempty"`
	NextToken    string        `json:"NextToken,omitempty"`
	Notification *Notification `json:"Notification"`
}

// DescribeSubscribersForNotificationResponse is the response of DescribeSubscribersForNotification.
type DescribeSubscribersForNotificationResponse struct {
	NextToken   string       `json:"NextToken,omitempty"`
	Subscribers []Subscriber `json:"Subscribers"`
}

// CreateBudgetActionRequest is the request of CreateBudgetAction.
type CreateBudgetActionRequest struct {
	AccountID        string           `json:"AccountId"`
	ActionThreshold  *ActionThreshold `json:"ActionThreshold"`
	ActionType       string           `json:"ActionType"`
	ApprovalModel    string           `json:"ApprovalModel"`
	BudgetName       string           `json:"BudgetName"`
	Definition       *Definition      `json:"Definition"`
	ExecutionRoleArn string           `json:"ExecutionRoleArn"`
	NotificationType string           `json:"NotificationType"`
	ResourceTags     []ResourceTag    `json:"ResourceTags,omitempty"`
	Subscribers      []Subscriber     `json:"Subscribers"`
}

// CreateBudgetActionResponse is the response of CreateBudgetAction.
type CreateBudgetActionResponse struct {
	AccountID  string `json:"AccountId"`
	ActionID   string `json:"ActionId"`
	BudgetName string `json:"BudgetName"`
}

// UpdateBudgetActionRequest is the request of UpdateBudgetAction.
type UpdateBudgetActionRequest struct {
	AccountID        string           `json:"AccountId"`
	ActionID         string           `json:"ActionId"`
	ActionThreshold  *ActionThreshold `json:"ActionThreshold,omitempty"`
	ApprovalModel    string           `json:"ApprovalModel,omitempty"`
	BudgetName       string           `json:"BudgetName"`
	Definition       *Definition      `json:"Definition,omitempty"`
	ExecutionRoleArn string           `json:"ExecutionRoleArn,omitempty"`
	NotificationType string           `json:"NotificationType,omitempty"`
	Subscribers      []Subscriber     `json:"Subscribers,omitempty"`
}

// UpdateBudgetActionResponse is the response of UpdateBudgetAction.
type UpdateBudgetActionResponse struct {
	AccountID  string  `json:"AccountId"`
	BudgetName string  `json:"BudgetName"`
	NewAction  *Action `json:"NewAction"`
	OldAction  *Action `json:"OldAction"`
}

// BudgetActionRequest is the shared request of the Describe/Delete budget
// action operations, which identify an action by budget name and action ID.
type BudgetActionRequest struct {
	AccountID  string `json:"AccountId"`
	ActionID   string `json:"ActionId"`
	BudgetName string `json:"BudgetName"`
}

// BudgetActionResponse is the shared response of DescribeBudgetAction and
// DeleteBudgetAction.
type BudgetActionResponse struct {
	AccountID  string  `json:"AccountId"`
	Action     *Action `json:"Action"`
	BudgetName string  `json:"BudgetName"`
}

// DescribeBudgetActionsForBudgetRequest is the request of DescribeBudgetActionsForBudget.
type DescribeBudgetActionsForBudgetRequest struct {
	AccountID  string `json:"AccountId"`
	BudgetName string `json:"BudgetName"`
	MaxResults *int32 `json:"MaxResults,omitempty"`
	NextToken  string `json:"NextToken,omitempty"`
}

// DescribeBudgetActionsForAccountRequest is the request of DescribeBudgetActionsForAccount.
type DescribeBudgetActionsForAccountRequest struct {
	AccountID  string   `json:"AccountId"`
	MaxResults *int32   `json:"MaxResults,omitempty"`
	Metrics    []string `json:"Metrics,omitempty"`
	NextToken  string   `json:"NextToken,omitempty"`
}

// DescribeBudgetActionsResponse is the response of the DescribeBudgetActionsFor* operations.
type DescribeBudgetActionsResponse struct {
	Actions   []Action `json:"Actions"`
	NextToken string   `json:"NextToken,omitempty"`
}

// DescribeBudgetActionHistoriesRequest is the request of DescribeBudgetActionHistories.
type DescribeBudgetActionHistoriesRequest struct {
	AccountID  string      `json:"AccountId"`
	ActionID   string      `json:"ActionId"`
	BudgetName string      `json:"BudgetName"`
	MaxResults *int32      `json:"MaxResults,omitempty"`
	NextToken  string      `json:"NextToken,omitempty"`
	TimePeriod *TimePeriod `json:"TimePeriod,omitempty"`
}

// DescribeBudgetActionHistoriesResponse is the response of DescribeBudgetActionHistories.
type DescribeBudgetActionHistoriesResponse struct {
	ActionHistories []ActionHistory `json:"ActionHistories"`
	NextToken       string          `json:"NextToken,omitempty"`
}

// ExecuteBudgetActionRequest is the request of ExecuteBudgetAction.
type ExecuteBudgetActionRequest struct {
	AccountID     string `json:"AccountId"`
	ActionID      string `json:"ActionId"`
	BudgetName    string `json:"BudgetName"`
	ExecutionType string `json:"ExecutionType"`
}

// ExecuteBudgetActionResponse is the response of ExecuteBudgetAction.
type ExecuteBudgetActionResponse struct {
	AccountID     string `json:"AccountId"`
	ActionID      string `json:"ActionId"`
	BudgetName    string `json:"BudgetName"`
	ExecutionType string `json:"ExecutionType"`
}

// TagResourceRequest is the request of TagResource.
type TagResourceRequest struct {
	ResourceARN  string        `json:"ResourceARN"`
	ResourceTags []ResourceTag `json:"ResourceTags"`
}

// UntagResourceRequest is the request of UntagResource.
type UntagResourceRequest struct {
	ResourceARN     string   `json:"ResourceARN"`
	ResourceTagKeys []string `json:"ResourceTagKeys"`
}

// ListTagsForResourceRequest is the request of ListTagsForResource.
type ListTagsForResourceRequest struct {
	ResourceARN string `json:"ResourceARN"`
}

// ListTagsForResourceResponse is the response of ListTagsForResource.
type ListTagsForResourceResponse struct {
	ResourceTags []ResourceTag `json:"ResourceTags"`
}

// EmptyResponse is the body of operations that return nothing.
type EmptyResponse struct{}

// accountScope extracts the AccountId every account-scoped request carries.
type accountScope struct {
	AccountID string `json:"AccountId"`
}
