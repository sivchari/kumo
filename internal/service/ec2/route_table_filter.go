package ec2

// How a route was made, as AWS spells the origin of a route.
const (
	routeOriginCreateRouteTable = "CreateRouteTable"
	routeOriginCreateRoute      = "CreateRoute"

	// localGatewayID is the target of the route within the VPC, which every
	// route table is created with.
	localGatewayID = "local"
)
