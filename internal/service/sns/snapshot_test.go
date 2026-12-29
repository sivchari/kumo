package sns

import "testing"

// attributesOfFirst returns the attributes of the first item a List call gave.
func attributesOfFirst[T any](items []T, attributes func(T) map[string]string, err error) (map[string]string, error) {
	if err != nil {
		return nil, err
	}

	return attributes(items[0]), nil
}

// copyCase holds what a call handed out and reads the same map again.
type copyCase struct {
	name         string
	held, stored func() (map[string]string, error)
}

// assertCopies writes to what each call handed out and expects the storage not
// to see it. The cases write to the same maps, so they do not run in parallel.
func assertCopies(t *testing.T, cases []copyCase) {
	t.Helper()

	for _, tt := range cases {
		held, err := tt.held()
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}

		held[tt.name] = "the caller's own"

		stored, err := tt.stored()
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}

		if _, ok := stored[tt.name]; ok {
			t.Errorf("%s hands out the stored attributes", tt.name)
		}
	}
}

// A caller that holds what it was given shares nothing with the storage, which
// keeps writing to its own maps under its lock.
func TestMemoryStorage_SubscriptionReadsReturnCopies(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	store := NewMemoryStorage("")

	topic, err := store.CreateTopic(ctx, "copies", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	created, err := store.Subscribe(ctx, topic.ARN, protocolSQS, "arn:aws:sqs:us-east-1:000000000000:q",
		map[string]string{subscriptionAttrRawMessageDelivery: attrValueTrue})
	if err != nil {
		t.Fatal(err)
	}

	get := func() (map[string]string, error) {
		got, err := store.GetSubscription(ctx, created.ARN)
		if err != nil {
			return nil, err
		}

		return got.SubscriptionAttributes, nil
	}
	of := func(s *Subscription) map[string]string { return s.SubscriptionAttributes }

	assertCopies(t, []copyCase{
		{"GetSubscription", get, get},
		{"ListSubscriptions", func() (map[string]string, error) {
			got, _, err := store.ListSubscriptions(ctx, "")

			return attributesOfFirst(got, of, err)
		}, get},
		{"ListSubscriptionsByTopic", func() (map[string]string, error) {
			got, _, err := store.ListSubscriptionsByTopic(ctx, topic.ARN, "")

			return attributesOfFirst(got, of, err)
		}, get},
	})
}

func TestMemoryStorage_TopicReadsReturnCopies(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	store := NewMemoryStorage("")
	attributes := func(topic *Topic, err error) (map[string]string, error) {
		if err != nil {
			return nil, err
		}

		return topic.Attributes, nil
	}
	create := func() (map[string]string, error) {
		return attributes(store.CreateTopic(ctx, "copies", map[string]string{attrDisplayName: "Copies"}, nil))
	}

	// The first call creates the topic, the later ones find it.
	if _, err := create(); err != nil {
		t.Fatal(err)
	}

	get := func() (map[string]string, error) {
		return attributes(store.GetTopic(ctx, store.buildTopicARN("copies")))
	}

	assertCopies(t, []copyCase{
		{"GetTopic", get, get},
		{"CreateTopic", create, get},
		{"ListTopics", func() (map[string]string, error) {
			got, _, err := store.ListTopics(ctx, "")
			if err != nil {
				return nil, err
			}

			return got[0].Attributes, nil
		}, get},
	})
}

func TestMemoryStorage_PlatformReadsReturnCopies(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	store := NewMemoryStorage("")

	app, err := store.CreatePlatformApplication(ctx, "app", platformGCM, map[string]string{attrPlatformCredential: "secret"})
	if err != nil {
		t.Fatal(err)
	}

	endpoint, err := store.CreatePlatformEndpoint(ctx, app.ARN, "device", nil)
	if err != nil {
		t.Fatal(err)
	}

	application := func() (map[string]string, error) {
		got, err := store.GetPlatformApplication(ctx, app.ARN)
		if err != nil {
			return nil, err
		}

		return got.Attributes, nil
	}
	device := func() (map[string]string, error) {
		got, err := store.GetEndpoint(ctx, endpoint.ARN)
		if err != nil {
			return nil, err
		}

		return got.Attributes, nil
	}

	assertCopies(t, []copyCase{
		{"GetPlatformApplication", application, application},
		{"ListPlatformApplications", func() (map[string]string, error) {
			got, _, err := store.ListPlatformApplications(ctx, "")

			return attributesOfFirst(got, func(a *PlatformApplication) map[string]string { return a.Attributes }, err)
		}, application},
		{"GetEndpoint", device, device},
		{"ListEndpointsByPlatformApplication", func() (map[string]string, error) {
			got, _, err := store.ListEndpointsByPlatformApplication(ctx, app.ARN, "")

			return attributesOfFirst(got, func(e *PlatformEndpoint) map[string]string { return e.Attributes }, err)
		}, device},
	})
}
