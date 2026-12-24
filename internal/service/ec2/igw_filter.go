package ec2

// internetGatewayFilters are the DescribeInternetGateways filters.
var internetGatewayFilters = filterTable[*InternetGateway]{
	held: map[string]func(*InternetGateway) []string{
		"attachment.state":    gatewayAttachmentValues(func(a InternetGatewayAttachment) string { return a.State }),
		"attachment.vpc-id":   gatewayAttachmentValues(func(a InternetGatewayAttachment) string { return a.VpcID }),
		"internet-gateway-id": func(g *InternetGateway) []string { return []string{g.InternetGatewayID} },
		filterNameOwnerID:     accountValues[*InternetGateway],
	},
	tags: func(g *InternetGateway) []Tag { return g.Tags },
}

// gatewayAttachmentValues builds the filter getter for an attribute of an
// internet gateway's attachments.
func gatewayAttachmentValues(get func(InternetGatewayAttachment) string) func(*InternetGateway) []string {
	return func(g *InternetGateway) []string {
		out := make([]string, 0, len(g.Attachments))
		for _, a := range g.Attachments {
			out = append(out, get(a))
		}

		return out
	}
}
