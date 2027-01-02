//go:build integration

package integration

import (
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
)

func TestRoute53_CreateHostedZoneLimits(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)

	// The longest label, and four of them make the longest name.
	label := strings.Repeat("a", 63)
	longest := strings.Join([]string{label, label, label, label}, ".")

	create := func(edit func(*route53.CreateHostedZoneInput)) error {
		input := &route53.CreateHostedZoneInput{
			Name:            aws.String("r53-create-limits.example"),
			CallerReference: aws.String(uniqueName("r53-create-limits")),
		}
		edit(input)

		out, err := client.CreateHostedZone(t.Context(), input)
		if err == nil {
			deleteZoneOnCleanup(t, client, aws.ToString(out.HostedZone.Id))
		}

		return err
	}
	name := func(name string) func(*route53.CreateHostedZoneInput) {
		return func(in *route53.CreateHostedZoneInput) { in.Name = aws.String(name) }
	}
	comment := func(comment string) func(*route53.CreateHostedZoneInput) {
		return func(in *route53.CreateHostedZoneInput) {
			in.HostedZoneConfig = &types.HostedZoneConfig{Comment: aws.String(comment)}
		}
	}

	for _, tt := range []struct {
		refused string
		edit    func(*route53.CreateHostedZoneInput)
		code    string
	}{
		{"a space", name("r53 limits.example"), "InvalidDomainName"},
		{"a letter outside ASCII", name("r53-limité.example"), "InvalidDomainName"},
		{"an empty label", name("r53..example"), "InvalidDomainName"},
		{"a label of 64", name("a" + label + ".example"), "InvalidDomainName"},
		{"a name of 257", name(longest + ".a"), "InvalidDomainName"},
		{"a wildcard", name("*.r53-limits.example"), "InvalidDomainName"},
		{"a reference of 129", func(in *route53.CreateHostedZoneInput) {
			in.CallerReference = aws.String(strings.Repeat("r", 129))
		}, "InvalidInput"},
		{"a comment of 257", comment(strings.Repeat("c", 257)), "InvalidInput"},
		{"an unknown VPC Region", func(in *route53.CreateHostedZoneInput) {
			in.VPC = &types.VPC{VPCId: aws.String("vpc-r53-limits"), VPCRegion: "moon-1"}
		}, "InvalidInput"},
	} {
		if got := route53RefusalOf(t, create(tt.edit)); got.Code != tt.code {
			t.Errorf("%s = %+v, want %s", tt.refused, got, tt.code)
		}
	}

	for allowed, edit := range map[string]func(*route53.CreateHostedZoneInput){
		"the longest name":     name(longest),
		"escapes and symbols":  name(`r53\040limits_!.example`),
		"a wildcard not first": name("www.*.r53-limits.example"),
		"the longest reference": func(in *route53.CreateHostedZoneInput) {
			reference := uniqueName("r53-longest")
			in.CallerReference = aws.String(reference + strings.Repeat("r", 128-len(reference)))
		},
		"the longest comment": comment(strings.Repeat("c", 256)),
		// The AWS SDKs know this Region; the API reference does not list it.
		"a VPC in me-west-1": func(in *route53.CreateHostedZoneInput) {
			in.VPC = &types.VPC{VPCId: aws.String("vpc-r53-limits"), VPCRegion: "me-west-1"}
		},
	} {
		if err := create(edit); err != nil {
			t.Errorf("%s: %v", allowed, err)
		}
	}
}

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
