package iam

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	serviceLinkedRolePath    = "/aws-service-role/"
	serviceLinkedSuffix      = ".amazonaws.com"
	serviceLinkedRolePrefix  = "AWSServiceRoleFor"
	maxCustomSuffixLength    = 64
	deletionSucceeded        = "SUCCEEDED"
	deletionTaskPrefix       = "task" + serviceLinkedRolePath
	errUnmodifiableEntity    = "UnmodifiableEntity"
	defaultMaxSessionSeconds = 3600
)

// serviceLinkedRoleNames holds the role names AWS documents for a service
// principal, each on the page above it. A service that is not here gets a name
// built from its principal, which need not be the one AWS gives.
var serviceLinkedRoleNames = map[string]string{
	// https://docs.aws.amazon.com/autoscaling/ec2/userguide/autoscaling-service-linked-role.html
	"autoscaling.amazonaws.com": "AWSServiceRoleForAutoScaling",
	// https://docs.aws.amazon.com/AmazonECS/latest/developerguide/using-service-linked-roles-for-clusters.html
	"ecs.amazonaws.com": "AWSServiceRoleForECS",
	// https://docs.aws.amazon.com/AmazonRDS/latest/UserGuide/UsingWithRDS.IAM.ServiceLinkedRoles.html
	"rds.amazonaws.com": "AWSServiceRoleForRDS",
	// https://docs.aws.amazon.com/opensearch-service/latest/developerguide/slr-aos.html
	"opensearchservice.amazonaws.com": "AWSServiceRoleForAmazonOpenSearchService",
	// https://docs.aws.amazon.com/eks/latest/userguide/using-service-linked-roles-eks.html
	"eks.amazonaws.com": "AWSServiceRoleForAmazonEKS",
	// https://docs.aws.amazon.com/eks/latest/userguide/using-service-linked-roles-eks-nodegroups.html
	"eks-nodegroup.amazonaws.com": "AWSServiceRoleForAmazonEKSNodegroup",
	// https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/service-linked-roles-spot-instance-requests.html
	"spot.amazonaws.com": "AWSServiceRoleForEC2Spot",
	// https://docs.aws.amazon.com/AmazonElastiCache/latest/red-ug/using-service-linked-roles.html
	"elasticache.amazonaws.com": "AWSServiceRoleForElastiCache",
	// https://docs.aws.amazon.com/elasticbeanstalk/latest/dg/using-service-linked-roles-monitoring.html
	"elasticbeanstalk.amazonaws.com": "AWSServiceRoleForElasticBeanstalk",
	// https://docs.aws.amazon.com/guardduty/latest/ug/slr-permissions.html
	"guardduty.amazonaws.com": "AWSServiceRoleForAmazonGuardDuty",
	// https://docs.aws.amazon.com/awscloudtrail/latest/userguide/using-service-linked-roles-create-slr-for-org-trails.html
	"cloudtrail.amazonaws.com": "AWSServiceRoleForCloudTrail",
	// https://docs.aws.amazon.com/redshift/latest/mgmt/using-service-linked-roles.html
	"redshift.amazonaws.com": "AWSServiceRoleForRedshift",
	// https://docs.aws.amazon.com/elasticloadbalancing/latest/userguide/elb-service-linked-roles.html
	"elasticloadbalancing.amazonaws.com": "AWSServiceRoleForElasticLoadBalancing",
	// https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/spot-fleet-prerequisites.html
	"spotfleet.amazonaws.com": "AWSServiceRoleForEC2SpotFleet",
	// https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/lambda-edge-permissions.html
	"replicator.lambda.amazonaws.com": "AWSServiceRoleForLambdaReplicator",
	// https://docs.aws.amazon.com/msk/latest/developerguide/slr-permissions.html
	"kafka.amazonaws.com": "AWSServiceRoleForKafka",
	// https://docs.aws.amazon.com/apigateway/latest/developerguide/using-service-linked-roles.html
	"ops.apigateway.amazonaws.com": "AWSServiceRoleForAPIGateway",
	// https://docs.aws.amazon.com/autoscaling/application/userguide/application-auto-scaling-service-linked-roles.html
	"dynamodb.application-autoscaling.amazonaws.com": "AWSServiceRoleForApplicationAutoScaling_DynamoDBTable",
	// https://docs.aws.amazon.com/autoscaling/application/userguide/application-auto-scaling-service-linked-roles.html
	"ecs.application-autoscaling.amazonaws.com": "AWSServiceRoleForApplicationAutoScaling_ECSService",
	// https://docs.aws.amazon.com/autoscaling/application/userguide/application-auto-scaling-service-linked-roles.html
	"rds.application-autoscaling.amazonaws.com": "AWSServiceRoleForApplicationAutoScaling_RDSCluster",
	// https://docs.aws.amazon.com/autoscaling/application/userguide/application-auto-scaling-service-linked-roles.html
	"lambda.application-autoscaling.amazonaws.com": "AWSServiceRoleForApplicationAutoScaling_LambdaConcurrency",
	// The two pages below give the role name, not the service principal.
	// https://docs.aws.amazon.com/opensearch-service/latest/developerguide/slr-aos.html
	"es.amazonaws.com": "AWSServiceRoleForAmazonElasticsearchService",
	// https://docs.aws.amazon.com/organizations/latest/userguide/orgs_integrate_services.html
	"organizations.amazonaws.com": "AWSServiceRoleForOrganizations",
}

// CreateServiceLinkedRoleResponse represents a CreateServiceLinkedRole
// response.
type CreateServiceLinkedRoleResponse struct {
	CreateServiceLinkedRoleResult CreateRoleResult `xml:"CreateServiceLinkedRoleResult"`
	ResponseMetadata              ResponseMetadata `xml:"ResponseMetadata"`
}

// DeleteServiceLinkedRoleResult holds the task that deletes a role.
type DeleteServiceLinkedRoleResult struct {
	DeletionTaskID string `xml:"DeletionTaskId"`
}

// DeleteServiceLinkedRoleResponse represents a DeleteServiceLinkedRole
// response.
type DeleteServiceLinkedRoleResponse struct {
	DeleteServiceLinkedRoleResult DeleteServiceLinkedRoleResult `xml:"DeleteServiceLinkedRoleResult"`
	ResponseMetadata              ResponseMetadata              `xml:"ResponseMetadata"`
}

// GetServiceLinkedRoleDeletionStatusResult holds the state of a deletion.
type GetServiceLinkedRoleDeletionStatusResult struct {
	Status string `xml:"Status"`
}

// GetServiceLinkedRoleDeletionStatusResponse represents a
// GetServiceLinkedRoleDeletionStatus response.
type GetServiceLinkedRoleDeletionStatusResponse struct {
	GetServiceLinkedRoleDeletionStatusResult GetServiceLinkedRoleDeletionStatusResult `xml:"GetServiceLinkedRoleDeletionStatusResult"`
	ResponseMetadata                         ResponseMetadata                         `xml:"ResponseMetadata"`
}

// serviceLinkedRoleName returns the name of the role of a service.
func serviceLinkedRoleName(serviceName, suffix string) string {
	name, ok := serviceLinkedRoleNames[serviceName]
	if !ok {
		name = serviceLinkedRolePrefix

		words := strings.FieldsFunc(strings.TrimSuffix(serviceName, serviceLinkedSuffix), func(r rune) bool { return r == '.' || r == '-' })
		for _, word := range words {
			name += strings.ToUpper(word[:1]) + word[1:]
		}
	}

	if suffix != "" {
		name += "_" + suffix
	}

	return name
}

// modifiableRoleLocked is roleLocked for a change that only the service of a
// service-linked role may make to it; the caller must hold s.mu.
func (s *MemoryStorage) modifiableRoleLocked(name string) (string, *Role, error) {
	key, role, err := s.roleLocked(name)
	if err != nil {
		return "", nil, err
	}

	if role.ServiceLinkedService != "" {
		return "", nil, &Error{
			Code: errUnmodifiableEntity,
			Message: fmt.Sprintf("Cannot perform the operation on the service-linked role %s: only %s can modify or delete it.",
				role.RoleName, role.ServiceLinkedService),
		}
	}

	return key, role, nil
}

// CreateServiceLinkedRole creates the role a service assumes.
func (s *MemoryStorage) CreateServiceLinkedRole(_ context.Context, serviceName, roleName, description string) (*Role, error) {
	trust, err := json.Marshal(map[string]any{
		"Version": "2012-10-17",
		"Statement": []any{map[string]any{
			"Effect":    "Allow",
			"Principal": map[string]any{"Service": []string{serviceName}},
			"Action":    []string{"sts:AssumeRole"},
		}},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to encode the trust policy: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, _, exists := findName(s.Roles, roleName); exists {
		return nil, &Error{
			Code:    errInvalidInput,
			Message: fmt.Sprintf("Service role name %s has been taken in this account, please try a different suffix.", roleName),
		}
	}

	path := serviceLinkedRolePath + serviceName + "/"
	role := &Role{
		RoleName:                 roleName,
		RoleID:                   generateID("AROA"),
		Arn:                      fmt.Sprintf("arn:aws:iam::%s:role%s%s", s.accountID, path, roleName),
		Path:                     path,
		CreateDate:               time.Now().UTC(),
		AssumeRolePolicyDocument: string(trust),
		Description:              description,
		MaxSessionDuration:       defaultMaxSessionSeconds,
		AttachedPolicies:         []AttachedPolicy{},
		ServiceLinkedService:     serviceName,
	}
	s.Roles[roleName] = role

	s.saveLocked()

	return copyRole(role), nil
}

// DeleteServiceLinkedRole deletes a service-linked role at once and returns the
// ID of the deletion.
func (s *MemoryStorage) DeleteServiceLinkedRole(_ context.Context, roleName string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, role, err := s.roleLocked(roleName)
	if err != nil {
		return "", err
	}

	if role.ServiceLinkedService == "" {
		return "", &Error{Code: errNoSuchEntity, Message: fmt.Sprintf("The service-linked role %s cannot be found.", roleName)}
	}

	for _, profile := range s.InstanceProfiles {
		profile.Roles = slices.DeleteFunc(profile.Roles, func(r Role) bool { return r.RoleName == key })
	}

	delete(s.Roles, key)

	task := deletionTaskPrefix + role.ServiceLinkedService + "/" + role.RoleName + "/" + uuid.New().String()
	s.DeletionTasks = append(s.DeletionTasks, task)

	s.saveLocked()

	return task, nil
}

// ServiceLinkedRoleDeletionStatus reports the state of a deletion.
func (s *MemoryStorage) ServiceLinkedRoleDeletionStatus(_ context.Context, taskID string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if !slices.Contains(s.DeletionTasks, taskID) {
		return "", &Error{Code: errNoSuchEntity, Message: fmt.Sprintf("Deletion task %s cannot be found.", taskID)}
	}

	return deletionSucceeded, nil
}

// CreateServiceLinkedRole handles the CreateServiceLinkedRole action.
func (s *Service) CreateServiceLinkedRole(w http.ResponseWriter, r *http.Request) {
	serviceName, suffix := getFormValue(r, "AWSServiceName"), getFormValue(r, "CustomSuffix")
	description := getFormValue(r, "Description")

	var serviceErr *Error

	switch {
	case serviceName == "":
		serviceErr = missingParam("AWSServiceName")
	case serviceName == serviceLinkedSuffix || !strings.HasSuffix(serviceName, serviceLinkedSuffix) ||
		!namePattern.MatchString(serviceName) || strings.Contains(serviceName, ".."):
		serviceErr = &Error{Code: errInvalidInput, Message: fmt.Sprintf("%s is not a valid service name.", serviceName)}
	}

	if !checkParams(w, serviceErr, validateOptionalNameMax("CustomSuffix", suffix, maxCustomSuffixLength), validateDescription(description)) {
		return
	}

	roleName := serviceLinkedRoleName(serviceName, suffix)
	if !checkParams(w, validateNameMax("RoleName", roleName, maxRoleNameLength)) {
		return
	}

	role, err := s.storage.CreateServiceLinkedRole(r.Context(), serviceName, roleName, description)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, CreateServiceLinkedRoleResponse{
		CreateServiceLinkedRoleResult: CreateRoleResult{Role: encodeRole(role)},
		ResponseMetadata:              newMetadata(),
	})
}

// DeleteServiceLinkedRole handles the DeleteServiceLinkedRole action.
func (s *Service) DeleteServiceLinkedRole(w http.ResponseWriter, r *http.Request) {
	roleName := getFormValue(r, "RoleName")
	if !checkParams(w, validateNameMax("RoleName", roleName, maxRoleNameLength)) {
		return
	}

	task, err := s.storage.DeleteServiceLinkedRole(r.Context(), roleName)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DeleteServiceLinkedRoleResponse{
		DeleteServiceLinkedRoleResult: DeleteServiceLinkedRoleResult{DeletionTaskID: task},
		ResponseMetadata:              newMetadata(),
	})
}

// GetServiceLinkedRoleDeletionStatus handles the
// GetServiceLinkedRoleDeletionStatus action.
func (s *Service) GetServiceLinkedRoleDeletionStatus(w http.ResponseWriter, r *http.Request) {
	taskID := getFormValue(r, "DeletionTaskId")
	if !checkParams(w, validateRequired("DeletionTaskId", taskID)) {
		return
	}

	status, err := s.storage.ServiceLinkedRoleDeletionStatus(r.Context(), taskID)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, GetServiceLinkedRoleDeletionStatusResponse{
		GetServiceLinkedRoleDeletionStatusResult: GetServiceLinkedRoleDeletionStatusResult{Status: status},
		ResponseMetadata:                         newMetadata(),
	})
}
