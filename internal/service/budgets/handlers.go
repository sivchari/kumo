package budgets

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

// handlerFunc is a type alias for handler functions.
type handlerFunc func(http.ResponseWriter, *http.Request)

// actionHandlers maps an X-Amz-Target operation name to its handler.
func (s *Service) actionHandlers() map[string]handlerFunc {
	return map[string]handlerFunc{
		"CreateBudget":                          s.CreateBudget,
		"DescribeBudget":                        s.DescribeBudget,
		"DescribeBudgets":                       s.DescribeBudgets,
		"UpdateBudget":                          s.UpdateBudget,
		"DeleteBudget":                          s.DeleteBudget,
		"DescribeBudgetPerformanceHistory":      s.DescribeBudgetPerformanceHistory,
		"DescribeBudgetSpend":                   s.DescribeBudgetSpend,
		"DescribeBudgetSpendForPrincipal":       s.DescribeBudgetSpendForPrincipal,
		"CreateNotification":                    s.CreateNotification,
		"UpdateNotification":                    s.UpdateNotification,
		"DeleteNotification":                    s.DeleteNotification,
		"DescribeNotificationsForBudget":        s.DescribeNotificationsForBudget,
		"DescribeBudgetNotificationsForAccount": s.DescribeBudgetNotificationsForAccount,
		"CreateSubscriber":                      s.CreateSubscriber,
		"UpdateSubscriber":                      s.UpdateSubscriber,
		"DeleteSubscriber":                      s.DeleteSubscriber,
		"DescribeSubscribersForNotification":    s.DescribeSubscribersForNotification,
		"CreateBudgetAction":                    s.CreateBudgetAction,
		"UpdateBudgetAction":                    s.UpdateBudgetAction,
		"DeleteBudgetAction":                    s.DeleteBudgetAction,
		"DescribeBudgetAction":                  s.DescribeBudgetAction,
		"DescribeBudgetActionsForBudget":        s.DescribeBudgetActionsForBudget,
		"DescribeBudgetActionsForAccount":       s.DescribeBudgetActionsForAccount,
		"DescribeBudgetActionHistories":         s.DescribeBudgetActionHistories,
		"ExecuteBudgetAction":                   s.ExecuteBudgetAction,
		"TagResource":                           s.TagResource,
		"UntagResource":                         s.UntagResource,
		"ListTagsForResource":                   s.ListTagsForResource,
	}
}

// DispatchAction dispatches the request to the appropriate handler.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	action := strings.TrimPrefix(r.Header.Get("X-Amz-Target"), targetPrefix+".")

	if handler, ok := s.actionHandlers()[action]; ok {
		handler(w, r)

		return
	}

	writeError(w, newError(errUnknownOperation, "The operation %s is not valid.", action))
}

// CreateBudget handles the CreateBudget API.
func (s *Service) CreateBudget(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.createBudget)
}

// DescribeBudget handles the DescribeBudget API.
func (s *Service) DescribeBudget(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.describeBudget)
}

// DescribeBudgets handles the DescribeBudgets API.
func (s *Service) DescribeBudgets(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.describeBudgets)
}

// UpdateBudget handles the UpdateBudget API.
func (s *Service) UpdateBudget(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.updateBudget)
}

// DeleteBudget handles the DeleteBudget API.
func (s *Service) DeleteBudget(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.deleteBudget)
}

// DescribeBudgetPerformanceHistory handles the DescribeBudgetPerformanceHistory API.
func (s *Service) DescribeBudgetPerformanceHistory(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.describeBudgetPerformanceHistory)
}

// DescribeBudgetSpend handles the DescribeBudgetSpend API.
func (s *Service) DescribeBudgetSpend(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.describeBudgetSpend)
}

// DescribeBudgetSpendForPrincipal handles the DescribeBudgetSpendForPrincipal API.
func (s *Service) DescribeBudgetSpendForPrincipal(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.describeBudgetSpendForPrincipal)
}

// CreateNotification handles the CreateNotification API.
func (s *Service) CreateNotification(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.createNotification)
}

// UpdateNotification handles the UpdateNotification API.
func (s *Service) UpdateNotification(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.updateNotification)
}

// DeleteNotification handles the DeleteNotification API.
func (s *Service) DeleteNotification(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.deleteNotification)
}

// DescribeNotificationsForBudget handles the DescribeNotificationsForBudget API.
func (s *Service) DescribeNotificationsForBudget(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.describeNotificationsForBudget)
}

// DescribeBudgetNotificationsForAccount handles the DescribeBudgetNotificationsForAccount API.
func (s *Service) DescribeBudgetNotificationsForAccount(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.describeBudgetNotificationsForAccount)
}

// CreateSubscriber handles the CreateSubscriber API.
func (s *Service) CreateSubscriber(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.createSubscriber)
}

// UpdateSubscriber handles the UpdateSubscriber API.
func (s *Service) UpdateSubscriber(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.updateSubscriber)
}

// DeleteSubscriber handles the DeleteSubscriber API.
func (s *Service) DeleteSubscriber(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.deleteSubscriber)
}

// DescribeSubscribersForNotification handles the DescribeSubscribersForNotification API.
func (s *Service) DescribeSubscribersForNotification(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.describeSubscribersForNotification)
}

// CreateBudgetAction handles the CreateBudgetAction API.
func (s *Service) CreateBudgetAction(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.createBudgetAction)
}

// UpdateBudgetAction handles the UpdateBudgetAction API.
func (s *Service) UpdateBudgetAction(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.updateBudgetAction)
}

// DeleteBudgetAction handles the DeleteBudgetAction API.
func (s *Service) DeleteBudgetAction(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.deleteBudgetAction)
}

// DescribeBudgetAction handles the DescribeBudgetAction API.
func (s *Service) DescribeBudgetAction(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.describeBudgetAction)
}

// DescribeBudgetActionsForBudget handles the DescribeBudgetActionsForBudget API.
func (s *Service) DescribeBudgetActionsForBudget(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.describeBudgetActionsForBudget)
}

// DescribeBudgetActionsForAccount handles the DescribeBudgetActionsForAccount API.
func (s *Service) DescribeBudgetActionsForAccount(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.describeBudgetActionsForAccount)
}

// DescribeBudgetActionHistories handles the DescribeBudgetActionHistories API.
func (s *Service) DescribeBudgetActionHistories(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, s.describeBudgetActionHistories)
}

// ExecuteBudgetAction handles the ExecuteBudgetAction API.
func (s *Service) ExecuteBudgetAction(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountScoped, func(req *ExecuteBudgetActionRequest) (*ExecuteBudgetActionResponse, error) {
		return s.executeBudgetAction(r.Context(), req)
	})
}

// TagResource handles the TagResource API.
func (s *Service) TagResource(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountFree, s.tagResource)
}

// UntagResource handles the UntagResource API.
func (s *Service) UntagResource(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountFree, s.untagResource)
}

// ListTagsForResource handles the ListTagsForResource API.
func (s *Service) ListTagsForResource(w http.ResponseWriter, r *http.Request) {
	serve(w, r, accountFree, s.listTagsForResource)
}

// Whether an operation's request carries an AccountId that must match the
// emulated account; the tagging operations address resources by ARN instead.
const (
	accountScoped = true
	accountFree   = false
)

// serve decodes the request, runs fn and writes its response or error.
func serve[Req, Resp any](w http.ResponseWriter, r *http.Request, checkAccount bool, fn func(*Req) (*Resp, error)) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, invalidParameter("Failed to read the request body"))

		return
	}

	var req Req
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, invalidParameter("Invalid request body"))

		return
	}

	if checkAccount {
		var scope accountScope
		if err := json.Unmarshal(body, &scope); err != nil {
			writeError(w, invalidParameter("Invalid request body"))

			return
		}

		if verr := validateAccountID(scope.AccountID); verr != nil {
			writeError(w, verr)

			return
		}
	}

	resp, err := fn(&req)
	if err != nil {
		writeError(w, err)

		return
	}

	service.WriteJSONResponse(w, service.ContentTypeAmzJSON11, resp)
}

// writeError writes an AWS Budgets error response. The API reference gives
// HTTP 400 for every service exception; only an unknown operation is a 404.
func writeError(w http.ResponseWriter, err error) {
	var bErr *Error
	if !errors.As(err, &bErr) {
		bErr = newError(errInternal, "%s", err.Error())
	}

	status := http.StatusBadRequest
	if bErr.Code == errUnknownOperation {
		status = http.StatusNotFound
	}

	service.WriteJSONError(w, service.ContentTypeAmzJSON11, bErr.Code, bErr.Message, status)
}
