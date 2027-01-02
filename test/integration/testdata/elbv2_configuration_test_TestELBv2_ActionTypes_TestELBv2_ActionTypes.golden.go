{
  "443": [
    {
      "AuthenticateOidcConfig": {
        "AuthenticationRequestExtraParams": {
          "display": "page",
          "prompt": "login"
        },
        "AuthorizationEndpoint": "https://idp.example.com/authorize",
        "ClientId": "client",
        "Issuer": "https://idp.example.com",
        "OnUnauthenticatedRequest": "authenticate",
        "Scope": "openid",
        "SessionCookieName": "AWSELBAuthSessionCookie",
        "SessionTimeout": 3600,
        "TokenEndpoint": "https://idp.example.com/token",
        "UserInfoEndpoint": "https://idp.example.com/userinfo"
      },
      "Order": 1,
      "Type": "authenticate-oidc"
    },
    {
      "Order": 2,
      "Type": "forward"
    }
  ],
  "444": [
    {
      "AuthenticateCognitoConfig": {
        "OnUnauthenticatedRequest": "deny",
        "Scope": "openid email",
        "SessionCookieName": "session",
        "SessionTimeout": 604800,
        "UserPoolArn": "arn:aws:cognito-idp:us-east-1:000000000000:userpool/pool",
        "UserPoolClientId": "client",
        "UserPoolDomain": "sign-in"
      },
      "Order": 1,
      "Type": "authenticate-cognito"
    },
    {
      "Order": 2,
      "Type": "forward"
    }
  ],
  "445": [
    {
      "JwtValidationConfig": {
        "AdditionalClaims": [
          {
            "Format": "string-array",
            "Name": "aud",
            "Values": [
              "one",
              "two"
            ]
          }
        ],
        "Issuer": "https://idp.example.com",
        "JwksEndpoint": "https://idp.example.com/keys"
      },
      "Order": 1,
      "Type": "jwt-validation"
    },
    {
      "Order": 2,
      "Type": "forward"
    }
  ],
  "80": [
    {
      "RedirectConfig": {
        "Host": "#{host}",
        "Path": "/#{path}",
        "Port": "443",
        "Protocol": "HTTPS",
        "Query": "#{query}",
        "StatusCode": "HTTP_301"
      },
      "Type": "redirect"
    }
  ],
  "81": [
    {
      "FixedResponseConfig": {
        "ContentType": "text/plain",
        "MessageBody": "down",
        "StatusCode": "503"
      },
      "Type": "fixed-response"
    }
  ]
}