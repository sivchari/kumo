package batch

import (
	"fmt"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

// Kinds of Batch resources, as their ARNs name them.
const (
	kindComputeEnvironment = "compute-environment"
	kindJob                = "job"
	kindJobDefinition      = "job-definition"
	kindJobQueue           = "job-queue"
	kindSchedulingPolicy   = "scheduling-policy"
)

// serviceName names Batch in ARNs, in the credential scope and in kumo itself.
const serviceName = "batch"

// arnRegion is the region of every ARN kumo makes for Batch.
const arnRegion = "us-east-1"

// arnParts is the number of colon separated parts of an ARN; the last one may hold colons of its own.
const arnParts = 6

// resourceARN returns the ARN of the resource of a kind.
func resourceARN(kind, name string) string {
	return fmt.Sprintf("arn:aws:batch:%s:%s:%s/%s", arnRegion, service.AccountID(), kind, name)
}

// resourceName returns the name of the resource of a kind that id, a name or an ARN, refers to.
//
// It returns "", which names nothing, for an ARN of another service, account or
// kind of resource. The region is not compared: kumo's ARNs do not follow the
// region of the client.
func resourceName(kind, id string) string {
	if !strings.HasPrefix(id, "arn:") {
		return id
	}

	parts := strings.SplitN(id, ":", arnParts)
	if len(parts) != arnParts || parts[2] != serviceName || parts[4] != service.AccountID() {
		return ""
	}

	name, ok := strings.CutPrefix(parts[5], kind+"/")
	if !ok {
		return ""
	}

	return name
}

// resourceNames returns the name each of ids refers to, so that a name and its ARN read the same.
func resourceNames(kind string, ids []string) []string {
	names := make([]string, 0, len(ids))
	for _, id := range ids {
		names = append(names, resourceName(kind, id))
	}

	return names
}

// notExist returns the refusal of an id that refers to no resource of a kind.
func notExist(kind, id string) *Error {
	if !strings.HasPrefix(id, "arn:") {
		id = resourceARN(kind, id)
	}

	return unknownARN(id)
}

// unknownARN returns the refusal of what was given as an ARN and names nothing.
func unknownARN(arn string) *Error {
	return &Error{Code: errClient, Message: arn + " does not exist."}
}
