# Changelog

## 0.2.0
- `Client.API` is every LinkSnap feature route, one method each (generated from the API spec: `api_generated.go`), sent like every other call; `Get`/`Post`/`Patch`/`Put`/`Delete` on it stay the raw escape hatch. The low-level `*APIClient` that `Client.API` used to be is `Client.Raw`.
- The API key goes as `Authorization: ApiKey <key>`, which is what the LinkSnap API reads (it was sent as `Bearer`). A per-call `lsk_…` token goes the same way; a session or access token stays `Bearer`.
- `Billing.Checkout` / `Billing.Downgrade` send the plan as `plan` (they sent `planId`, which the API rejected); `CheckoutResult` is the API's answer: `CheckoutURL`, `SessionID`, `SubscriptionID`, `InvoiceID` (it was a `URL` the API never sent).
- A test checks every hand-written method's route against the API spec (`backend/openapi.json`).

## 0.1.0
- Initial release. Module path is github.com/hachimi-cat/linksnap-go.
