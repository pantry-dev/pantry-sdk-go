# Changelog

All notable changes to the Pantry Go SDK
(`github.com/shifyannnn/pantry-go`) are documented here. This repository
is not tagged yet; everything below the Unreleased heading is the initial
implementation. Format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]

### Fixed

- `Insert` with a slice now POSTs every element in order. Previously only
  the first element was sent and the rest were silently dropped. A failure
  midway returns the error and leaves earlier rows in place (the API has
  no transaction); an empty slice sends no request.

### Added

- `Count(ctx)` terminal call returning the server-side filtered total
  (the list envelope's `Total`), and `ExecuteList` returning the full
  `ListResult` envelope.
- Typed database schema & permissions on the client: `ListCollections`,
  `GetCollection`, `CreateCollection`, `DeleteCollection`, `AddField`,
  `ListPermissions`, `SetPermissions`, `DeletePermissions` (service key
  required by the API).
- Query builder `Or()`: combines the flat filter group with OR instead
  of AND.

Initial implementation (predates this changelog):


- `NewClient` / `NewServiceClient`: project URL parsing (full project
  URL or bare origin + project ID), automatic `X-Pantry-Key` header,
  end-user bearer token plumbing (`AccessToken` / `OnToken`), and
  `{request_id,status,data|error}` envelope unwrapping into `Error` with
  `Status`, `Code`, and `RequestID`. Standard library only.
- Database query builder (`client.From(table)`): `Select`, filters
  (`Eq`, `Neq`, `Gt`, `Gte`, `Lt`, `Lte`, `Like`, `ILike`, `In`, `Is`,
  `IsNot`), `Order`, `Limit`, `Range`, `ByID`, `Insert`, `Update`,
  `Delete`. Filtered update/delete resolve matching rows and PATCH/DELETE
  per row (the API has no bulk mutation).
- Read-only `SQL(ctx, ...)` on the service client (refused locally on
  anon clients).
- Auth end-user client: `SignUp`, `SignIn`, `SignOut`, `GetUser`,
  `Refresh`, password reset request/reset, change password, email
  verification request/resend, magic link request/consume, OAuth
  providers list and start URL.
- Storage client: bucket list/create/update, object list/upload
  (including `UploadReader`)/download/remove/move (rename), and signed
  URLs.
- Realtime channel over SSE: `On`, `Subscribe`, `Send` (broadcast),
  `Presence`.
- Raw `HTTPClient()` escape hatch for service-side administration routes
  the typed surface does not cover (schema, permissions, auth admin).
