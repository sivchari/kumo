{
  "by ARN": [
    "4 default=false if host-header [host api.example.com] [api.example.com] then forward blue:1 green:3 "
  ],
  "by listener": [
    "4 default=false if host-header [host api.example.com] [api.example.com] then forward blue:1 green:3 ",
    "30 default=false if path-pattern [path /b /a] [/b /a] then forward green",
    "200 default=false if source-ip [source 10.0.0.0/8] if http-request-method [method PUT] then forward green",
    "default default=true then forward blue"
  ],
  "created": [
    "30 1 conditions",
    "4 1 conditions",
    "200 2 conditions"
  ]
}