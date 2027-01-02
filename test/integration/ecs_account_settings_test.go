//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/sivchari/golden"
)

// The value a principal has of an account setting is the one it put, else the
// default of the account, which Terraform's account setting resource manages.
func TestECS_AccountSettings(t *testing.T) {
	client := newECSClient(t)
	ctx := t.Context()
	trunking, insights := types.SettingNameAwsvpcTrunking, types.SettingNameContainerInsights
	other := aws.String("arn:aws:iam::000000000000:user/other")
	setDefault := func(ctx context.Context, name types.SettingName, value string) {
		t.Helper()

		if _, err := client.PutAccountSettingDefault(ctx, &ecs.PutAccountSettingDefaultInput{
			Name: name, Value: &value,
		}); err != nil {
			t.Fatal(err)
		}
	}
	// The settings outlive the test, and other clusters take the insights.
	t.Cleanup(func() {
		ctx := context.Background()
		setDefault(ctx, trunking, "disabled")
		setDefault(ctx, insights, "disabled")

		for _, principal := range []*string{nil, other} {
			_, _ = client.DeleteAccountSetting(ctx, &ecs.DeleteAccountSettingInput{Name: trunking, PrincipalArn: principal})
		}
	})

	got := map[string]any{}
	list := func(step string, in ecs.ListAccountSettingsInput) {
		t.Helper()

		out, err := client.ListAccountSettings(ctx, &in)
		if err != nil {
			t.Fatal(err)
		}

		values := []string{}
		for _, s := range out.Settings {
			values = append(values, string(s.Name)+"="+aws.ToString(s.Value)+" of "+aws.ToString(s.PrincipalArn))
		}

		got[step] = values
	}
	effective := ecs.ListAccountSettingsInput{Name: trunking, EffectiveSettings: true}
	put := ecs.ListAccountSettingsInput{Name: trunking}
	ofOther := ecs.ListAccountSettingsInput{Name: trunking, EffectiveSettings: true, PrincipalArn: other}

	list("1 none put", effective)
	setDefault(ctx, trunking, "enabled")
	list("2 default", effective)
	list("2 default, put by the principal", put)

	if _, err := client.PutAccountSetting(ctx, &ecs.PutAccountSettingInput{
		Name: trunking, Value: aws.String("disabled"),
	}); err != nil {
		t.Fatal(err)
	}

	list("3 overridden", effective)
	list("3 overridden, put by the principal", put)
	list("3 another principal", ofOther)
	list("3 filtered by another value", ecs.ListAccountSettingsInput{
		Name: trunking, Value: aws.String("enabled"), EffectiveSettings: true,
	})

	deleted, err := client.DeleteAccountSetting(ctx, &ecs.DeleteAccountSettingInput{Name: trunking})
	if err != nil {
		t.Fatal(err)
	}

	got["4 deleted"] = aws.ToString(deleted.Setting.Value)
	list("4 after delete", effective)

	setDefault(ctx, insights, "enhanced")

	name := aws.String(uniqueECSName("insights"))
	createECSCluster(t, client, *name)

	clusters, err := client.DescribeClusters(ctx, &ecs.DescribeClustersInput{
		Clusters: []string{*name}, Include: []types.ClusterField{types.ClusterFieldSettings},
	})
	if err != nil {
		t.Fatal(err)
	}

	got["5 insights of a new cluster"] = aws.ToString(clusters.Clusters[0].Settings[0].Value)

	var pages [][]types.SettingName

	paginator := ecs.NewListAccountSettingsPaginator(client, &ecs.ListAccountSettingsInput{
		EffectiveSettings: true, MaxResults: 5,
	})
	for paginator.HasMorePages() {
		out, err := paginator.NextPage(ctx)
		if err != nil {
			t.Fatal(err)
		}

		var names []types.SettingName
		for _, s := range out.Settings {
			names = append(names, s.Name)
		}

		pages = append(pages, names)
	}

	got["6 pages of all settings"] = pages

	refused := func(name types.SettingName, value string) string {
		t.Helper()

		_, err := client.PutAccountSettingDefault(ctx, &ecs.PutAccountSettingDefaultInput{Name: name, Value: &value})

		return ecsCodeOf(t, err)
	}
	got["7 value of another setting"] = refused(trunking, "enhanced")
	got["7 read-only setting"] = refused(types.SettingNameGuardDutyActivate, "on")
	got["7 unknown setting"] = refused("none", "enabled")

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}
