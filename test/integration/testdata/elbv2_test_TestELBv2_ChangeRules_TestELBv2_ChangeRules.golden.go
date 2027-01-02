{
  "1 modified": [
    "4 default=false if host-header [host api.example.com] [api.example.com] then forward green",
    "30 default=false if path-pattern [path /changed] [/changed] then forward green",
    "200 default=false if source-ip [source 10.0.0.0/8] if http-request-method [method PUT] then forward green",
    "default default=true then forward blue"
  ],
  "2 priorities set": [
    "5 default=false if source-ip [source 10.0.0.0/8] if http-request-method [method PUT] then forward green",
    "30 default=false if path-pattern [path /changed] [/changed] then forward green",
    "300 default=false if host-header [host api.example.com] [api.example.com] then forward green",
    "default default=true then forward blue"
  ],
  "3 one deleted": [
    "5 default=false if source-ip [source 10.0.0.0/8] if http-request-method [method PUT] then forward green",
    "30 default=false if path-pattern [path /changed] [/changed] then forward green",
    "default default=true then forward blue"
  ]
}