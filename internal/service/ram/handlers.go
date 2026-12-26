package ram

import (
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// Values of resourceOwner.
const (
	ownerSelf          = "SELF"
	ownerOtherAccounts = "OTHER-ACCOUNTS"
)

const featureSetStandard = "STANDARD"

// noContent is the result of an operation that answers with an empty body.
type noContent struct{}

// serve decodes the request body of an operation, runs it and writes the
// outcome.
func serve[Req any](w http.ResponseWriter, r *http.Request, operation func(*Req) (any, *Error)) {
	var req Req

	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeError(w, newError(errInvalidParameter, "The request body is not valid."))

		return
	}

	result, opErr := operation(&req)
	if opErr != nil {
		writeError(w, opErr)

		return
	}

	writeResult(w, result)
}

func writeResult(w http.ResponseWriter, result any) {
	if _, empty := result.(noContent); empty {
		w.Header().Set("X-Amzn-Requestid", uuid.NewString())
		w.WriteHeader(http.StatusOK)

		return
	}

	service.WriteJSONResponse(w, service.ContentTypeJSON, result)
}

func writeError(w http.ResponseWriter, err *Error) {
	w.Header().Set("X-Amzn-Errortype", err.Code)
	service.WriteJSONError(w, service.ContentTypeJSON, err.Code, err.Message, err.status())
}

// once runs apply, answering a repeat of a request made with a client token
// with the response of the first one. request holds the token and everything
// else that a repeat must not change.
func (s *Service) once(operation, token string, request any, apply func(token string) (any, *Error)) (any, *Error) {
	if token == "" {
		return apply(uuid.NewString())
	}

	fingerprint, err := json.Marshal(request)
	if err != nil {
		return nil, newError(errInvalidParameter, "The request cannot be encoded.")
	}

	s.tokenMu.Lock()
	defer s.tokenMu.Unlock()

	key := operation + " " + token

	response, replayErr := s.storage.Replay(key, string(fingerprint))
	if replayErr != nil {
		return nil, replayErr
	}

	if response != nil {
		return response, nil
	}

	result, applyErr := apply(token)
	if applyErr != nil {
		return nil, applyErr
	}

	if data, err := json.Marshal(result); err == nil {
		s.storage.Remember(key, string(fingerprint), data)
	}

	return result, nil
}

// checkARN reports a missing or malformed ARN in the named member.
func checkARN(member, arn string) *Error {
	if arn == "" {
		return newError(errInvalidParameter, "%s is required.", member)
	}

	if _, ok := parseARN(arn); !ok {
		return newError(errMalformedArn, "The specified %s is not valid: %s", member, arn)
	}

	return nil
}

func checkShareARN(arn string) *Error {
	return checkARN("resourceShareArn", arn)
}

// selectShares returns the shares with the ARNs, all of which must exist, or
// every share when there are none. No account shares anything with this one.
func (s *Service) selectShares(resourceOwner string, arns []string) ([]Share, *Error) {
	if resourceOwner != ownerSelf && resourceOwner != ownerOtherAccounts {
		return nil, newError(errInvalidParameter, "resourceOwner must be %s or %s.", ownerSelf, ownerOtherAccounts)
	}

	if err := s.checkSharesExist(arns); err != nil {
		return nil, err
	}

	if resourceOwner == ownerOtherAccounts {
		return nil, nil
	}

	return filterByARN(s.storage.Shares(), arns), nil
}

func (s *Service) checkSharesExist(arns []string) *Error {
	for _, arn := range arns {
		if err := checkShareARN(arn); err != nil {
			return err
		}

		if _, err := s.storage.Share(arn); err != nil {
			return err
		}
	}

	return nil
}

func filterByARN(shares []Share, arns []string) []Share {
	if len(arns) == 0 {
		return shares
	}

	return slices.DeleteFunc(shares, func(share Share) bool { return !slices.Contains(arns, share.ARN) })
}

// epoch returns t as seconds since 1970, or 0 for the zero time.
func epoch(t time.Time) float64 {
	if t.IsZero() {
		return 0
	}

	return float64(t.UnixMilli()) / float64(time.Second/time.Millisecond)
}

func toResourceShare(share *Share) ResourceShare {
	out := ResourceShare{
		AllowExternalPrincipals: share.AllowExternalPrincipals,
		CreationTime:            epoch(share.CreatedAt),
		FeatureSet:              featureSetStandard,
		LastUpdatedTime:         epoch(share.UpdatedAt),
		Name:                    share.Name,
		OwningAccountID:         share.Owner,
		ResourceShareARN:        share.ARN,
		Status:                  share.Status,
		Tags:                    share.Tags,
	}

	if share.RetainSharing != nil {
		out.ResourceShareConfiguration = &ResourceShareConfiguration{
			RetainSharingOnAccountLeaveOrganization: share.RetainSharing,
		}
	}

	return out
}

// CreateResourceShare handles POST /createresourceshare.
func (s *Service) CreateResourceShare(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(req *CreateResourceShareRequest) (any, *Error) {
		return s.once("CreateResourceShare", req.ClientToken, req, func(token string) (any, *Error) {
			spec, err := shareSpec(req)
			if err != nil {
				return nil, err
			}

			share, err := s.storage.CreateResourceShare(spec)
			if err != nil {
				return nil, err
			}

			return ResourceShareResponse{ClientToken: token, ResourceShare: toResourceShare(&share)}, nil
		})
	})
}

// shareSpec validates a CreateResourceShare request.
func shareSpec(req *CreateResourceShareRequest) (*ShareSpec, *Error) {
	if req.Name == "" {
		return nil, newError(errInvalidParameter, "name is required.")
	}

	if err := validateTags(req.Tags); err != nil {
		return nil, err
	}

	permissionARNs, err := onePermissionPerType(req.PermissionARNs)
	if err != nil {
		return nil, err
	}

	entities, err := entitiesOf(req.Principals, req.ResourceARNs, req.Sources, service.AccountID())
	if err != nil {
		return nil, err
	}

	spec := &ShareSpec{
		Name:                    req.Name,
		AllowExternalPrincipals: req.AllowExternalPrincipals == nil || *req.AllowExternalPrincipals,
		Tags:                    req.Tags,
		PermissionARNs:          permissionARNs,
		Entities:                entities,
	}

	if req.ResourceShareConfiguration != nil {
		spec.RetainSharing = req.ResourceShareConfiguration.RetainSharingOnAccountLeaveOrganization
	}

	return spec, nil
}

// onePermissionPerType returns the permissions, each once, checking that no
// two apply to the same resource type.
func onePermissionPerType(arns []string) ([]string, *Error) {
	var unique []string

	types := make(map[string]bool, len(arns))

	for _, arn := range arns {
		permission, err := lookupPermission(arn)
		if err != nil {
			return nil, err
		}

		if slices.Contains(unique, arn) {
			continue
		}

		if types[permission.resourceType] {
			return nil, newError(errInvalidParameter,
				"Only one permission can be associated for %s.", permission.resourceType)
		}

		types[permission.resourceType] = true

		unique = append(unique, arn)
	}

	return unique, nil
}

// GetResourceShares handles POST /getresourceshares.
func (s *Service) GetResourceShares(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(req *GetResourceSharesRequest) (any, *Error) {
		statuses := []string{"", "PENDING", statusActive, "FAILED", "DELETING", statusDeleted}
		if !slices.Contains(statuses, req.ResourceShareStatus) {
			return nil, newError(errInvalidParameter, "resourceShareStatus is not valid: %s", req.ResourceShareStatus)
		}

		shares, err := s.selectShares(req.ResourceOwner, req.ResourceShareARNs)
		if err != nil {
			return nil, err
		}

		shares = slices.DeleteFunc(shares, func(share Share) bool { return !matchesShare(&share, req) })

		selected, next, err := paginate(shares, page{req.MaxResults, req.NextToken})
		if err != nil {
			return nil, err
		}

		out := GetResourceSharesResponse{NextToken: next, ResourceShares: make([]ResourceShare, 0, len(selected))}
		for i := range selected {
			out.ResourceShares = append(out.ResourceShares, toResourceShare(&selected[i]))
		}

		return out, nil
	})
}

// matchesShare reports whether the share passes the filters of the request.
func matchesShare(share *Share, req *GetResourceSharesRequest) bool {
	if req.Name != "" && share.Name != req.Name {
		return false
	}

	if req.ResourceShareStatus != "" && share.Status != req.ResourceShareStatus {
		return false
	}

	if req.PermissionARN != "" && !usesPermission(share, req.PermissionARN, req.PermissionVersion) {
		return false
	}

	for _, filter := range req.TagFilters {
		if !slices.ContainsFunc(share.Tags, func(t Tag) bool { return matchesTag(t, filter) }) {
			return false
		}
	}

	return true
}

func usesPermission(share *Share, arn string, version *int) bool {
	if version != nil && *version != 1 {
		return false
	}

	return slices.ContainsFunc(share.Permissions, func(p SharePermission) bool { return p.ARN == arn })
}

func matchesTag(tag Tag, filter TagFilter) bool {
	return tag.Key == filter.TagKey && (len(filter.TagValues) == 0 || slices.Contains(filter.TagValues, tag.Value))
}

// UpdateResourceShare handles POST /updateresourceshare.
func (s *Service) UpdateResourceShare(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(req *UpdateResourceShareRequest) (any, *Error) {
		return s.once("UpdateResourceShare", req.ClientToken, req, func(token string) (any, *Error) {
			if err := checkShareARN(req.ResourceShareARN); err != nil {
				return nil, err
			}

			share, err := s.storage.UpdateResourceShare(req.ResourceShareARN, req.Name, req.AllowExternalPrincipals)
			if err != nil {
				return nil, err
			}

			return ResourceShareResponse{ClientToken: token, ResourceShare: toResourceShare(&share)}, nil
		})
	})
}

// DeleteResourceShare handles DELETE /deleteresourceshare.
func (s *Service) DeleteResourceShare(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	req := DeleteResourceShareRequest{
		ClientToken:      query.Get("clientToken"),
		ResourceShareARN: query.Get("resourceShareArn"),
	}

	result, err := s.once("DeleteResourceShare", req.ClientToken, req, func(token string) (any, *Error) {
		if err := checkShareARN(req.ResourceShareARN); err != nil {
			return nil, err
		}

		if err := s.storage.DeleteResourceShare(req.ResourceShareARN); err != nil {
			return nil, err
		}

		return ReturnValueResponse{ClientToken: token, ReturnValue: true}, nil
	})
	if err != nil {
		writeError(w, err)

		return
	}

	writeResult(w, result)
}
