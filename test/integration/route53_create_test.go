//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
)

// A CallerReference creates one hosted zone, so a retried request cannot create
// a second.
func TestRoute53_CreateHostedZoneRetried(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	reference := uniqueName("r53-retried")

	create := func(name string) error {
		out, err := client.CreateHostedZone(t.Context(), &route53.CreateHostedZoneInput{
			Name: aws.String(name), CallerReference: aws.String(reference),
		})
		if err == nil {
			deleteZoneOnCleanup(t, client, aws.ToString(out.HostedZone.Id))
		}

		return err
	}

	if err := create("r53-retried.example"); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"r53-retried.example", "r53-retried-other.example"} {
		got := route53RefusalOf(t, create(name))
		if want := (route53Refusal{Status: 409, Code: "HostedZoneAlreadyExists"}); got != want {
			t.Errorf("second create of %s = %+v, want %+v", name, got, want)
		}
	}
}
