package ec2

import (
	"net/http"

	"github.com/google/uuid"
)

// DescribeRegions handles the DescribeRegions action. Honoured parameters:
// RegionName.N, AllRegions and Filter.N (region-name, endpoint, opt-in-status).
func (s *Service) DescribeRegions(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	regions, err := selectRegions(
		s.region,
		parseIndexedListFromForm(r.Form, "RegionName"),
		r.Form.Get("AllRegions") == valueTrue,
		parseFiltersFromForm(r.Form),
	)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLRegion, 0, len(regions))
	for _, reg := range regions {
		items = append(items, XMLRegion{
			OptInStatus:    reg.OptInStatus,
			RegionName:     reg.Name,
			RegionEndpoint: reg.Endpoint,
		})
	}

	writeEC2XMLResponse(w, XMLDescribeRegionsResponse{
		Xmlns:      ec2XMLNS,
		RequestID:  uuid.New().String(),
		RegionInfo: XMLRegionSet{Items: items},
	})
}

// DescribeAvailabilityZones handles the DescribeAvailabilityZones action.
// Honoured parameters: ZoneName.N, ZoneId.N, AllAvailabilityZones and Filter.N
// (group-name, opt-in-status, region-name, state, zone-id, zone-name,
// zone-type). AllAvailabilityZones is accepted but has no effect because
// every zone kumo exposes is already available without opting in.
func (s *Service) DescribeAvailabilityZones(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	zones, err := selectZones(
		s.region,
		parseIndexedListFromForm(r.Form, "ZoneName"),
		parseIndexedListFromForm(r.Form, "ZoneId"),
		parseFiltersFromForm(r.Form),
	)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLAvailabilityZone, 0, len(zones))
	for _, z := range zones {
		items = append(items, XMLAvailabilityZone{
			ZoneName:           z.Name,
			ZoneState:          z.State,
			OptInStatus:        z.OptInStatus,
			MessageSet:         XMLAvailabilityZoneMsgSet{Items: []XMLAvailabilityZoneMessage{}},
			RegionName:         z.RegionName,
			ZoneID:             z.ID,
			GroupName:          z.GroupName,
			NetworkBorderGroup: z.NetworkBorderGroup,
			ZoneType:           z.ZoneType,
		})
	}

	writeEC2XMLResponse(w, XMLDescribeAvailabilityZonesResponse{
		Xmlns:                ec2XMLNS,
		RequestID:            uuid.New().String(),
		AvailabilityZoneInfo: XMLAvailabilityZoneInfo{Items: items},
	})
}
