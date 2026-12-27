{
  "delete_two_destinations": {
    "Code": "InvalidParameterCombination",
    "Message": "DestinationIpv6CidrBlock cannot be specified together with DestinationPrefixListId"
  },
  "delete_unknown": {
    "Code": "InvalidRoute.NotFound",
    "Message": "No route with destination-ipv6-cidr-block 2001:db8::/32 in route table RESOURCE_ID"
  },
  "duplicate": {
    "Code": "RouteAlreadyExists",
    "Message": "The route already exists"
  },
  "ipv4_block_as_ipv6": {
    "Code": "InvalidParameterValue",
    "Message": "Value (10.1.0.0/24) for parameter destinationIpv6CidrBlock is invalid."
  },
  "prefix_list_only": {
    "Code": "MissingParameter",
    "Message": "The request must contain the parameter DestinationCidrBlock"
  },
  "replace_two_destinations": {
    "Code": "InvalidParameterCombination",
    "Message": "DestinationCidrBlock cannot be specified together with DestinationIpv6CidrBlock"
  },
  "two_destinations": {
    "Code": "InvalidParameterCombination",
    "Message": "DestinationCidrBlock cannot be specified together with DestinationIpv6CidrBlock"
  }
}