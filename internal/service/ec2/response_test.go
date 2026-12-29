package ec2

import (
	"context"
	"encoding/xml"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// actionParam is the form parameter that names the action of a Query request.
const actionParam = "Action"

// dispatch runs an action as the Query dispatcher of the server passes it on:
// the parameters in the form and, as JSON, in body.
func dispatch(t *testing.T, svc *Service, w http.ResponseWriter, form url.Values, body string) {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/?Action="+form.Get(actionParam),
		strings.NewReader(body))
	req.Form = form
	svc.DispatchAction(w, req)
}

// A response carries one request ID in its headers and its body, in the place
// of the one the server set before the action ran.
func TestDispatchAction_OneRequestID(t *testing.T) {
	t.Parallel()

	for name, action := range map[string]string{"success": "DescribeVpcs", "error": "NoSuchAction"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			rec := httptest.NewRecorder()
			rec.Header().Set("x-amz-request-id", "of-the-server")
			rec.Header().Set("x-amzn-RequestId", "of-the-server")
			dispatch(t, New(NewMemoryStorage()), rec, url.Values{actionParam: {action}}, `{}`)

			var body struct {
				Success string `xml:"requestId"`
				Error   string `xml:"RequestID"`
			}

			if err := xml.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}

			want := body.Success + body.Error
			sent := rec.Result().Header

			for _, header := range []string{"x-amz-request-id", "x-amzn-RequestId"} {
				if got := sent.Get(header); want == "" || got != want {
					t.Errorf("%s = %q, want the request ID %q of the body", header, got, want)
				}
			}
		})
	}
}

// A value that is not a boolean is refused, not ignored.
func TestDispatchAction_BadBoolean(t *testing.T) {
	t.Parallel()

	const vpcID = "VpcId"

	for _, tt := range []struct{ action, parameter, id string }{
		{"ModifySubnetAttribute", "MapPublicIpOnLaunch.Value", "SubnetId"},
		{"ModifySubnetAttribute", "AssignIpv6AddressOnCreation.Value", "SubnetId"},
		{"ModifyVpcAttribute", "EnableDnsSupport.Value", vpcID},
		{"ModifyVpcAttribute", "EnableDnsHostnames.Value", vpcID},
		{"AssociateAddress", "AllowReassociation", "InstanceId"},
		{"CreateVolume", "Encrypted", "AvailabilityZone"},
		{"CreateVolume", "MultiAttachEnabled", "AvailabilityZone"},
		{"CreateVpcEndpoint", "PrivateDnsEnabled", vpcID},
		{"ModifyVpcEndpoint", "PrivateDnsEnabled", "VpcEndpointId"},
	} {
		t.Run(tt.action+"/"+tt.parameter, func(t *testing.T) {
			t.Parallel()

			rec := httptest.NewRecorder()
			dispatch(t, New(NewMemoryStorage()), rec, url.Values{
				actionParam: {tt.action}, tt.id: {"x"}, "ServiceName": {"x"}, tt.parameter: {"yes"},
			}, `{}`)

			want := "Value (yes) for parameter " + tt.parameter + " is invalid"
			if body := html.UnescapeString(rec.Body.String()); !strings.Contains(body, want) {
				t.Errorf("status %d body %s, want %q", rec.Code, body, want)
			}
		})
	}
}

// untaggable is a storage that creates resources but cannot tag them.
type untaggable struct{ *MemoryStorage }

func (untaggable) CreateTags(context.Context, []string, []Tag) error {
	return &Error{Code: errInvalidParameter, Message: "cannot tag"}
}

// A creation whose tags cannot be applied is not answered as a success.
func TestCreateVpc_TagErrorReturned(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	dispatch(t, New(untaggable{NewMemoryStorage()}), rec, url.Values{
		actionParam:                       {"CreateVpc"},
		"TagSpecification.1.ResourceType": {"vpc"},
		"TagSpecification.1.Tag.1.Key":    {"Name"},
	}, `{"CidrBlock":"10.0.0.0/16"}`)

	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "cannot tag") {
		t.Errorf("status %d body %s, want the error of CreateTags", rec.Code, rec.Body)
	}
}
