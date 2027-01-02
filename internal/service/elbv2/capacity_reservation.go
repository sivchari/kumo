package elbv2

import (
	"context"
	"encoding/xml"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"
)

const capacityProvisioned = "provisioned"

// XMLMinimumLoadBalancerCapacity is the capacity reserved for a load balancer.
type XMLMinimumLoadBalancerCapacity struct {
	CapacityUnits int `xml:"CapacityUnits"`
}

// XMLCapacityReservationStatus is how far the reservation in a zone is.
type XMLCapacityReservationStatus struct {
	Code string `xml:"Code"`
}

// XMLZonalCapacityReservation is the part of a reservation in one zone.
type XMLZonalCapacityReservation struct {
	State                  XMLCapacityReservationStatus `xml:"State"`
	AvailabilityZone       string                       `xml:"AvailabilityZone"`
	EffectiveCapacityUnits float64                      `xml:"EffectiveCapacityUnits"`
}

// XMLCapacityReservationStates contains the parts of a reservation.
type XMLCapacityReservationStates struct {
	Members []XMLZonalCapacityReservation `xml:"member"`
}

// XMLCapacityReservationResult contains the capacity reservation of a load
// balancer. MinimumLoadBalancerCapacity is absent without a reservation, since
// a reservation of no units is a difference on every Terraform plan.
type XMLCapacityReservationResult struct {
	LastModifiedTime            string                          `xml:"LastModifiedTime,omitempty"`
	MinimumLoadBalancerCapacity *XMLMinimumLoadBalancerCapacity `xml:"MinimumLoadBalancerCapacity,omitempty"`
	CapacityReservationState    XMLCapacityReservationStates    `xml:"CapacityReservationState"`
}

// XMLDescribeCapacityReservationResponse is the XML response for
// DescribeCapacityReservation.
type XMLDescribeCapacityReservationResponse struct {
	XMLName          xml.Name                     `xml:"DescribeCapacityReservationResponse"`
	Xmlns            string                       `xml:"xmlns,attr"`
	Result           XMLCapacityReservationResult `xml:"DescribeCapacityReservationResult"`
	ResponseMetadata XMLResponseMetadata          `xml:"ResponseMetadata"`
}

// XMLModifyCapacityReservationResponse is the XML response for
// ModifyCapacityReservation.
type XMLModifyCapacityReservationResponse struct {
	XMLName          xml.Name                     `xml:"ModifyCapacityReservationResponse"`
	Xmlns            string                       `xml:"xmlns,attr"`
	Result           XMLCapacityReservationResult `xml:"ModifyCapacityReservationResult"`
	ResponseMetadata XMLResponseMetadata          `xml:"ResponseMetadata"`
}

// SetCapacityReservation reserves the capacity units for a load balancer; zero
// ends the reservation.
func (m *MemoryStorage) SetCapacityReservation(_ context.Context, arn string, units int) (*LoadBalancer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	lb, err := m.loadBalancerLocked(arn)
	if err != nil {
		return nil, err
	}

	lb.MinimumCapacityUnits = units
	lb.CapacityModified = time.Now()

	m.saveLocked()

	return lb.clone(), nil
}

// capacityReservation reports the reservation of a load balancer, which is in
// place at once and split evenly between its zones.
func capacityReservation(lb *LoadBalancer) XMLCapacityReservationResult {
	var result XMLCapacityReservationResult

	if !lb.CapacityModified.IsZero() {
		result.LastModifiedTime = lb.CapacityModified.UTC().Format("2006-01-02T15:04:05.000Z")
	}

	if lb.MinimumCapacityUnits == 0 {
		return result
	}

	result.MinimumLoadBalancerCapacity = &XMLMinimumLoadBalancerCapacity{CapacityUnits: lb.MinimumCapacityUnits}

	for _, zone := range lb.AvailabilityZones {
		result.CapacityReservationState.Members = append(result.CapacityReservationState.Members,
			XMLZonalCapacityReservation{
				State:                  XMLCapacityReservationStatus{Code: capacityProvisioned},
				AvailabilityZone:       zone.ZoneName,
				EffectiveCapacityUnits: float64(lb.MinimumCapacityUnits) / float64(len(lb.AvailabilityZones)),
			})
	}

	return result
}

// requestedCapacity returns the capacity units a request reserves, and zero
// when it ends the reservation.
func requestedCapacity(form url.Values) (int, error) {
	if form.Get("ResetCapacityReservation") == "true" {
		return 0, nil
	}

	units, err := intMember(form, "MinimumLoadBalancerCapacity.CapacityUnits")
	if err != nil {
		return 0, err
	}

	if units <= 0 {
		return 0, &Error{Code: errValidation, Message: "Specify capacity units above zero, or reset the reservation"}
	}

	return units, nil
}

// ModifyCapacityReservation handles the ModifyCapacityReservation action.
func (s *Service) ModifyCapacityReservation(w http.ResponseWriter, r *http.Request) {
	arn, ok := requiredMember(w, r, "LoadBalancerArn")
	if !ok {
		return
	}

	units, err := requestedCapacity(r.Form)
	if err != nil {
		handleELBError(w, err)

		return
	}

	lb, err := s.storage.SetCapacityReservation(r.Context(), arn, units)
	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLModifyCapacityReservationResponse{
		Xmlns:            elbXMLNS,
		Result:           capacityReservation(lb),
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DescribeCapacityReservation handles the DescribeCapacityReservation action,
// which Terraform calls on every read of a load balancer.
func (s *Service) DescribeCapacityReservation(w http.ResponseWriter, r *http.Request) {
	arn, ok := requiredMember(w, r, "LoadBalancerArn")
	if !ok {
		return
	}

	lbs, err := s.storage.DescribeLoadBalancers(r.Context(), []string{arn}, nil)
	if err != nil {
		handleELBError(w, err)

		return
	}

	if len(lbs) == 0 {
		writeELBError(w, errLoadBalancerNotFound, "Load balancer '"+arn+"' not found", http.StatusBadRequest)

		return
	}

	writeELBXMLResponse(w, XMLDescribeCapacityReservationResponse{
		Xmlns:            elbXMLNS,
		Result:           capacityReservation(lbs[0]),
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}
