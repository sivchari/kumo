//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/sivchari/golden"
)

// An account has one contact list, which can be read, changed and deleted.
func TestSESv2_ContactList(t *testing.T) {
	client := newSESv2Client(t)
	ctx := t.Context()

	const name = "sesv2-contacts"

	create := func(list string) error {
		_, err := client.CreateContactList(ctx, &sesv2.CreateContactListInput{
			ContactListName: aws.String(list),
			Description:     aws.String("first"),
			Tags:            []types.Tag{{Key: aws.String("team"), Value: aws.String("mail")}},
			Topics: []types.Topic{{
				TopicName:                 aws.String("news"),
				DisplayName:               aws.String("News"),
				DefaultSubscriptionStatus: types.SubscriptionStatusOptIn,
			}},
		})

		return err
	}

	if err := create(name); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteContactList(context.Background(), &sesv2.DeleteContactListInput{ContactListName: aws.String(name)})
	})

	assertAPIErrorCode(t, create(name), "AlreadyExistsException")
	assertAPIErrorCode(t, create(name+"-second"), "LimitExceededException")

	if _, err := client.UpdateContactList(ctx, &sesv2.UpdateContactListInput{
		ContactListName: aws.String(name),
		Description:     aws.String("second"),
		Topics: []types.Topic{{
			TopicName:                 aws.String("offers"),
			DisplayName:               aws.String("Offers"),
			DefaultSubscriptionStatus: types.SubscriptionStatusOptOut,
		}},
	}); err != nil {
		t.Fatal(err)
	}

	got, err := client.GetContactList(ctx, &sesv2.GetContactListInput{ContactListName: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "CreatedTimestamp", "LastUpdatedTimestamp")).Assert(t.Name()+"_get", got)

	listed, err := client.ListContactLists(ctx, &sesv2.ListContactListsInput{})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "LastUpdatedTimestamp")).Assert(t.Name()+"_list", listed)

	if _, err := client.DeleteContactList(ctx, &sesv2.DeleteContactListInput{ContactListName: aws.String(name)}); err != nil {
		t.Fatal(err)
	}

	_, err = client.GetContactList(ctx, &sesv2.GetContactListInput{ContactListName: aws.String(name)})
	assertAPIErrorCode(t, err, "NotFoundException")
}
