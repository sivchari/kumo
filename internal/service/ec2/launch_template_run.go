package ec2

import (
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

const (
	launchTemplateParam = "LaunchTemplate"

	// The tags EC2 puts on an instance launched from a template.
	tagLaunchTemplateID      = "aws:ec2launchtemplate:id"
	tagLaunchTemplateVersion = "aws:ec2launchtemplate:version"

	paramInstanceProfile = "IamInstanceProfile"
	paramSecurityGroupID = "SecurityGroupId"
	paramSecurityGroup   = "SecurityGroup"
	paramInterface       = "NetworkInterface"
	paramTagSpec         = "TagSpecification"
	paramDeviceIndex     = "DeviceIndex"
)

// RunInstancesRequest returns the launch the version describes, for a service
// that launches instances from a template. overrides holds RunInstances
// parameters, MinCount and MaxCount among them; they take precedence over the
// template.
func (t *ResolvedLaunchTemplate) RunInstancesRequest(overrides url.Values) (*RunInstancesRequest, error) {
	req := &RunInstancesRequest{}

	var err error

	if req.MinCount, err = formInt(overrides, "MinCount"); err != nil {
		return nil, err
	}

	if req.MaxCount, err = formInt(overrides, "MaxCount"); err != nil {
		return nil, err
	}

	if err := t.apply(req, overrides); err != nil {
		return nil, err
	}

	return req, nil
}

// apply fills req with the template's parameters overlaid with those of the
// launch request.
func (t *ResolvedLaunchTemplate) apply(req *RunInstancesRequest, request url.Values) error {
	form := mergeLaunchParams(t.Data, request)

	// Only Auto Scaling, EC2 Fleet and Spot Fleet choose an instance type from
	// attributes.
	if form.Get("InstanceType") == "" && len(subValues(form, "InstanceRequirements")) > 0 {
		return &Error{Code: errInvalidParameter, Message: "RunInstances does not support InstanceRequirements"}
	}

	req.ImageID = form.Get("ImageId")
	req.InstanceType = form.Get("InstanceType")
	req.KeyName = form.Get("KeyName")
	req.SubnetID = form.Get("SubnetId")
	req.PrivateIPAddress = form.Get("PrivateIpAddress")
	req.PlacementAZ = form.Get("Placement.AvailabilityZone")
	req.SecurityGroupIDs = parseIndexedListFromForm(form, paramSecurityGroupID)
	req.SecurityGroups = parseIndexedListFromForm(form, paramSecurityGroup)

	if err := completeLaunch(req, form); err != nil {
		return err
	}

	req.Launch.Tags = mergeTags(req.Launch.Tags, []Tag{
		{Key: tagLaunchTemplateID, Value: t.ID},
		{Key: tagLaunchTemplateVersion, Value: strconv.FormatInt(t.Version, 10)},
	})

	return nil
}

// completeLaunch reads the parameters of form that req does not hold yet and
// checks the launch.
func completeLaunch(req *RunInstancesRequest, form url.Values) error {
	if req.ImageID == "" {
		return &Error{Code: errCodeMissingParameter, Message: "The request must contain the parameter ImageId"}
	}

	launch, err := parseLaunchSettings(form)
	if err != nil {
		return err
	}

	req.Launch = *launch

	return mergeLaunchNetwork(req)
}

// hasParam reports whether form sets a parameter under one of the names.
func hasParam(form url.Values, names ...string) bool {
	for key := range form {
		name, _, _ := strings.Cut(key, ".")
		if slices.Contains(names, name) {
			return true
		}
	}

	return false
}

// mergeLaunchParams overlays the parameters of a launch request on those of a
// launch template version. Structures merge member by member, block device
// mappings by device name, network interfaces by device index and tags by key;
// a request that names security groups or an instance profile replaces the
// template's.
func mergeLaunchParams(data, request url.Values) url.Values {
	replaceGroups := hasParam(request, paramSecurityGroupID, paramSecurityGroup)
	replaceProfile := hasParam(request, paramInstanceProfile)

	out := url.Values{}

	for key, v := range data {
		name, _, _ := strings.Cut(key, ".")

		switch {
		case replaceGroups && (name == paramSecurityGroupID || name == paramSecurityGroup):
		case replaceProfile && name == paramInstanceProfile:
		case name == "RamDiskId":
			out["RamdiskId"] = v
		default:
			out[key] = v
		}
	}

	maps.Copy(out, request)
	maps.DeleteFunc(out, func(key string, _ []string) bool {
		name, _, _ := strings.Cut(key, ".")

		return name == launchDataMappings || name == paramInterface || name == paramTagSpec
	})

	mergeEntries(out, launchDataMappings, indexedGroups(data, launchDataMappings),
		indexedGroups(request, launchDataMappings), func(g map[string]string) string { return g["DeviceName"] }, overlayMapping)
	mergeEntries(out, paramInterface, templateInterfaces(data),
		indexedGroups(request, paramInterface), func(g map[string]string) string { return g[paramDeviceIndex] }, overlayInterface)
	mergeTagSpecifications(out, data, request)

	return out
}

// templateInterfaces returns the network interfaces of a template; one without
// a device index is the primary interface.
func templateInterfaces(data url.Values) []map[string]string {
	groups := indexedGroups(data, paramInterface)

	for _, g := range groups {
		if g[paramDeviceIndex] == "" {
			g[paramDeviceIndex] = "0"
		}
	}

	return groups
}

// mergeEntries writes the "<prefix>.N" entries of a launch to out: those of
// the template, each overlaid with the request's entry of the same identity,
// followed by the request's other entries.
func mergeEntries(
	out url.Values,
	prefix string,
	base, over []map[string]string,
	identity func(map[string]string) string,
	overlay func(base, over map[string]string) map[string]string,
) {
	for _, o := range over {
		i := slices.IndexFunc(base, func(b map[string]string) bool { return identity(b) == identity(o) })
		if i < 0 {
			base = append(base, o)

			continue
		}

		base[i] = overlay(base[i], o)
	}

	for i, g := range base {
		for field, v := range g {
			out.Set(fmt.Sprintf("%s.%d.%s", prefix, i+1, field), v)
		}
	}
}

// overlayMapping overlays a block device mapping. NoDevice on either side
// leaves nothing of the template's mapping to keep.
func overlayMapping(base, over map[string]string) map[string]string {
	_, suppressed := base["NoDevice"]
	if _, ok := over["NoDevice"]; ok || suppressed {
		return over
	}

	maps.Copy(base, over)

	return base
}

// overlayInterface overlays a network interface, whose security groups are
// replaced as a whole.
func overlayInterface(base, over map[string]string) map[string]string {
	if len(groupMembers(over, paramSecurityGroupID)) > 0 {
		maps.DeleteFunc(base, func(key, _ string) bool { return strings.HasPrefix(key, paramSecurityGroupID+".") })
	}

	maps.Copy(base, over)

	return base
}

// mergeTagSpecifications writes the tags of a launch to out, one
// specification for each resource type.
func mergeTagSpecifications(out, data, request url.Values) {
	var types []string

	tags := make(map[string][]Tag)

	for _, form := range []url.Values{data, request} {
		for _, spec := range indexedGroups(form, paramTagSpec) {
			resourceType := spec["ResourceType"]
			if _, ok := tags[resourceType]; !ok {
				types = append(types, resourceType)
			}

			var held []Tag
			for _, t := range indexedGroups(groupValues(spec), "Tag") {
				held = append(held, Tag{Key: t["Key"], Value: t["Value"]})
			}

			tags[resourceType] = mergeTags(tags[resourceType], held)
		}
	}

	for i, resourceType := range types {
		prefix := fmt.Sprintf("%s.%d.", paramTagSpec, i+1)
		out.Set(prefix+"ResourceType", resourceType)

		for j, t := range tags[resourceType] {
			out.Set(fmt.Sprintf("%sTag.%d.Key", prefix, j+1), t.Key)
			out.Set(fmt.Sprintf("%sTag.%d.Value", prefix, j+1), t.Value)
		}
	}
}
