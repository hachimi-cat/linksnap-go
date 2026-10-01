# linksnap (Go)

Official Go SDK for [LinkSnap](https://linksnap.forjio.com).

## Install

```bash
go get github.com/hachimi-cat/linksnap-go
```

## Quickstart

LinkSnap uses [Huudis](https://huudis.com) as its OIDC issuer. Pick one
of three ways to authenticate:

### 1. Static API key (CI / headless)

```go
package main

import (
    "context"
    "log"

    linksnap "github.com/hachimi-cat/linksnap-go"
)

func main() {
    c := linksnap.NewClient(linksnap.ClientOptions{
        APIKey: "lsk_live_xxx",
    })
    link, err := c.Links.Create(context.Background(), linksnap.LinksCreateInput{
        URL: "https://forjio.com",
    }, "")
    if err != nil {
        log.Fatal(err)
    }
    log.Printf("created %s", link.Slug)
}
```

### 2. Session (Huudis device flow)

```go
ctx := context.Background()
issuer := "https://huudis.com"
clientID := "oc_linksnap_cli"

start, _ := linksnap.StartDeviceFlow(ctx, linksnap.StartDeviceFlowOptions{
    Issuer: issuer, ClientID: clientID, Scope: "openid profile email offline_access",
})
log.Printf("visit %s and enter code %s", start.VerificationURI, start.UserCode)

tokens, _ := linksnap.PollDeviceToken(ctx, linksnap.PollDeviceTokenOptions{
    Issuer: issuer, ClientID: clientID, DeviceCode: start.DeviceCode, Interval: start.Interval,
})

sess := linksnap.NewSession(linksnap.SessionOptions{
    Issuer: issuer, ClientID: clientID,
    AccessToken:  tokens.AccessToken,
    RefreshToken: tokens.RefreshToken,
    ExpiresAt:    tokens.ExpiresAt,
})

c := linksnap.NewClient(linksnap.ClientOptions{Session: sess})
me, _ := c.Account.Me(ctx, "")
```

The client proactively refreshes within 5 minutes of expiry and
reactively retries once on 401 — single-flight, so concurrent calls
share the same refresh round-trip (avoids Huudis refresh-token-family
revocation).

### 3. Per-call token override

Every resource method accepts a final `authToken string` argument that
overrides whatever the client was constructed with — useful for
multi-tenant servers handling per-request user tokens.

```go
c.Account.Me(ctx, request.Header.Get("Authorization"))
```

## Verifying access tokens (server-side)

```go
claims, err := linksnap.VerifyAccessToken(
    r.Context(),
    r.Header.Get("Authorization"),
    linksnap.VerifyOptions{},
)
if err != nil {
    http.Error(w, err.Error(), http.StatusUnauthorized)
    return
}
log.Printf("authenticated as %s (account %s)", claims.Sub, claims.AccountID)
```

Falls back to `HUUDIS_ISSUER` / `HUUDIS_AUDIENCE` env vars. JWKS keys
are fetched per issuer and cached for one hour with rotation handling.

## Resources

| Namespace | Methods |
|---|---|
| `Links` | List, Get, Create, Update, Delete, Bulk, Export, Import |
| `Stats` | Show, Export, Workspace |
| `QR` | List, Get, Create, Delete, Download, Stats |
| `Tags` | List |
| `Domains` | List, Add, Verify, Remove |
| `Billing` | Plans, Plan, Subscription, Usage, History, Invoices, Checkout, Cancel, Downgrade |
| `Workspace` | Show, Rename, Members.List/Add/Remove |
| `APIKeys` | List, Create, Delete |
| `Account` | Me, Update, ChangePassword, Delete |
| _(top-level)_ | `Health()` |

## License

MIT
