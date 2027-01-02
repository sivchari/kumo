{
  "application": {
    "2015-05": false,
    "2016-08": true,
    "more than a page": true,
    "sorted": true
  },
  "named": [
    {
      "Ciphers": [
        {
          "Name": "TLS_AES_128_GCM_SHA256",
          "Priority": 1
        },
        {
          "Name": "TLS_AES_256_GCM_SHA384",
          "Priority": 2
        },
        {
          "Name": "TLS_CHACHA20_POLY1305_SHA256",
          "Priority": 3
        }
      ],
      "Name": "ELBSecurityPolicy-TLS13-1-3-2021-06",
      "SslProtocols": [
        "TLSv1.3"
      ],
      "SupportedLoadBalancerTypes": [
        "application",
        "network"
      ]
    }
  ],
  "network": {
    "2015-05": true,
    "2016-08": true,
    "more than a page": true,
    "sorted": true
  },
  "unknown": "SSLPolicyNotFound"
}