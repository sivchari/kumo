package cloudcontrol

import (
	"context"
	"errors"
	"fmt"

	"github.com/sivchari/kumo/internal/service/ec2"
)

// describeOne returns the EC2 resource the identifier names. EC2 reports a
// missing one with an error code of its own, notFoundCode, which describeOne
// turns into a NotFoundError.
func describeOne[T any](
	ctx context.Context,
	describe func(context.Context, []string) ([]T, error),
	identifier, kind, notFoundCode string,
) (T, error) {
	var zero T

	found, err := describe(ctx, []string{identifier})
	if err != nil {
		var ec2Err *ec2.Error
		if !errors.As(err, &ec2Err) || ec2Err.Code != notFoundCode {
			return zero, fmt.Errorf("failed to describe %s %s: %w", kind, identifier, err)
		}
	}

	if len(found) == 0 {
		return zero, &NotFoundError{Message: kind + " " + identifier + " does not exist"}
	}

	return found[0], nil
}
