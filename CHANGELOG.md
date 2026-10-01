# Changelog

## 0.4.0
- `Client.API`: the webhook delivery log — `WebhooksDeliveries(ctx, &WebhooksDeliveriesArgs{...})`, `WebhooksGetDeliveries(ctx, id)` (with every attempt), `WebhooksDeliveriesRetry(ctx, id)` — and `WebhooksEventTypes(ctx)` (the event catalog). LinkSnap now retries a failed delivery 1 min, 5 min, 25 min, 2 h and 12 h later and switches off an endpoint that keeps failing for a day; endpoints carry `consecutiveFailures`, `failingSince`, `disabledAt`, `disabledReason`, and `events` takes prefixes (`linksnap.link.*`).

## 0.3.0
- File uploads: `Client.API.QrCodesUploadLogo(ctx, &QrCodesUploadLogoArgs{Logo: FormFile{Name, Content}})` sends the logo as `multipart/form-data` (it was generated with no input and could not upload anything), with the client's credential, 401 refresh and envelope handling. The part is typed from `Name` (`logo.png` → `image/png`), which the API checks (PNG, JPEG or SVG).

## 0.2.0
- `Client.API` is every LinkSnap feature route, one method each (generated from the API spec: `api_generated.go`), sent like every other call; `Get`/`Post`/`Patch`/`Put`/`Delete` on it stay the raw escape hatch. The low-level `*APIClient` that `Client.API` used to be is `Client.Raw`.
- The API key goes as `Authorization: ApiKey <key>`, which is what the LinkSnap API reads (it was sent as `Bearer`). A per-call `lsk_…` token goes the same way; a session or access token stays `Bearer`.
- `Billing.Checkout` / `Billing.Downgrade` send the plan as `plan` (they sent `planId`, which the API rejected); `CheckoutResult` is the API's answer: `CheckoutURL`, `SessionID`, `SubscriptionID`, `InvoiceID` (it was a `URL` the API never sent).
- A test checks every hand-written method's route against the API spec (`backend/openapi.json`).

## 0.1.0
- Initial release. Module path is github.com/hachimi-cat/linksnap-go.
