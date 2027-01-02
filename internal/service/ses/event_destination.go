package ses

import (
	"errors"
	"net/http"
	"strings"
	"unicode"

	"github.com/sivchari/kumo/internal/service/sesv2"
)

const (
	errEventDestinationExists  = "EventDestinationAlreadyExists"
	errEventDestinationMissing = "EventDestinationDoesNotExist"
)

const attributeEventDestinations = "eventDestinations"

// CreateConfigurationSetEventDestination handles the
// CreateConfigurationSetEventDestination action.
func (s *Service) CreateConfigurationSetEventDestination(w http.ResponseWriter, r *http.Request) {
	s.updateConfigurationSet(w, r, "CreateConfigurationSetEventDestination", func(set *sesv2.ConfigurationSet, p params) error {
		return eventDestinationError(set.AddEventDestination(eventDestination(p)))
	})
}

// UpdateConfigurationSetEventDestination handles the
// UpdateConfigurationSetEventDestination action.
func (s *Service) UpdateConfigurationSetEventDestination(w http.ResponseWriter, r *http.Request) {
	s.updateConfigurationSet(w, r, "UpdateConfigurationSetEventDestination", func(set *sesv2.ConfigurationSet, p params) error {
		return eventDestinationError(set.ReplaceEventDestination(eventDestination(p)))
	})
}

// DeleteConfigurationSetEventDestination handles the
// DeleteConfigurationSetEventDestination action.
func (s *Service) DeleteConfigurationSetEventDestination(w http.ResponseWriter, r *http.Request) {
	s.updateConfigurationSet(w, r, "DeleteConfigurationSetEventDestination", func(set *sesv2.ConfigurationSet, p params) error {
		return eventDestinationError(set.RemoveEventDestination(p.text("EventDestinationName")))
	})
}

// eventDestinationError gives what a set refuses about a destination the codes
// of SES v1, apart from those about the set itself.
func eventDestinationError(err error) error {
	var refused *Error
	if !errors.As(err, &refused) {
		return err
	}

	switch refused.Code {
	case sesv2.CodeAlreadyExists:
		return &Error{Code: errEventDestinationExists, Message: refused.Message}
	case sesv2.CodeNotFound:
		return &Error{Code: errEventDestinationMissing, Message: refused.Message}
	default:
		return err
	}
}

// eventDestination returns the destination that the fields of a request give.
func eventDestination(p params) *sesv2.EventDestination {
	const prefix = "EventDestination."

	destination := &sesv2.EventDestination{
		Name:    p.text(prefix + "Name"),
		Enabled: p.flag(prefix + "Enabled"),
	}

	for _, eventType := range p.list(prefix + "MatchingEventTypes") {
		destination.MatchingEventTypes = append(destination.MatchingEventTypes, upperSnake(eventType))
	}

	if arn := p.text(prefix + "SNSDestination.TopicARN"); arn != "" {
		destination.SnsDestination = &sesv2.SnsDestination{TopicArn: arn}
	}

	if arn := p.text(prefix + "KinesisFirehoseDestination.DeliveryStreamARN"); arn != "" {
		destination.KinesisFirehoseDestination = &sesv2.KinesisFirehoseDestination{
			DeliveryStreamArn: arn,
			IamRoleArn:        p.text(prefix + "KinesisFirehoseDestination.IAMRoleARN"),
		}
	}

	if dimensions := p.members(prefix + "CloudWatchDestination.DimensionConfigurations"); len(dimensions) > 0 {
		destination.CloudWatchDestination = &sesv2.CloudWatchDestination{}

		for _, d := range dimensions {
			destination.CloudWatchDestination.DimensionConfigurations = append(
				destination.CloudWatchDestination.DimensionConfigurations,
				sesv2.DimensionConfiguration{
					DimensionName:         d.text("DimensionName"),
					DimensionValueSource:  upperSnake(d.text("DimensionValueSource")),
					DefaultDimensionValue: d.text("DefaultDimensionValue"),
				})
		}
	}

	return destination
}

// upperSnake turns a name of SES v1, such as "renderingFailure", into that of
// SES v2, "RENDERING_FAILURE".
func upperSnake(name string) string {
	var b strings.Builder

	for _, r := range name {
		if unicode.IsUpper(r) {
			b.WriteByte('_')
		}

		b.WriteRune(unicode.ToUpper(r))
	}

	return b.String()
}

// lowerCamel is the reverse of upperSnake.
func lowerCamel(name string) string {
	words := strings.Split(strings.ToLower(name), "_")
	for i := 1; i < len(words); i++ {
		if words[i] != "" {
			words[i] = strings.ToUpper(words[i][:1]) + words[i][1:]
		}
	}

	return strings.Join(words, "")
}

// describeEventDestinations returns the destinations as SES v1 shows them. It
// has no EventBridge destinations, so one made with SES v2 shows without its
// place.
func describeEventDestinations(destinations []*sesv2.EventDestination) *XMLEventDestinations {
	result := &XMLEventDestinations{}

	for _, d := range destinations {
		member := XMLEventDestination{Name: d.Name, Enabled: d.Enabled}
		for _, eventType := range d.MatchingEventTypes {
			member.MatchingEventTypes.Member = append(member.MatchingEventTypes.Member, lowerCamel(eventType))
		}

		if d.SnsDestination != nil {
			member.SNSDestination = &XMLSNSDestination{TopicARN: d.SnsDestination.TopicArn}
		}

		if firehose := d.KinesisFirehoseDestination; firehose != nil {
			member.KinesisFirehoseDestination = &XMLFirehoseDestination{
				IAMRoleARN:        firehose.IamRoleArn,
				DeliveryStreamARN: firehose.DeliveryStreamArn,
			}
		}

		member.CloudWatchDestination = describeDimensions(d.CloudWatchDestination)
		result.Member = append(result.Member, member)
	}

	return result
}

func describeDimensions(d *sesv2.CloudWatchDestination) *XMLCloudWatchDestination {
	if d == nil {
		return nil
	}

	result := &XMLCloudWatchDestination{}
	for _, dimension := range d.DimensionConfigurations {
		result.DimensionConfigurations.Member = append(result.DimensionConfigurations.Member, XMLDimensionConfiguration{
			DimensionName:         dimension.DimensionName,
			DimensionValueSource:  lowerCamel(dimension.DimensionValueSource),
			DefaultDimensionValue: dimension.DefaultDimensionValue,
		})
	}

	return result
}
