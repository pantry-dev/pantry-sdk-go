# pantry-go

Official Go client for Pantry projects (database, auth, storage, realtime).
Standard library only — no third-party dependencies.

## Install

```bash
go get github.com/shifyannnn/pantry-go
```

## Quickstart

```go
import pantry "github.com/shifyannnn/pantry-go"

client := pantry.NewClient(pantry.Options{
    URL: "https://pantry.example.com/v1/projects/prj_…",
    Key: ANON_KEY,
})

rows, err := client.From("tasks").Eq("done", false).Order("title", true).Limit(10).Execute(ctx)
_, err = client.From("tasks").Insert(map[string]any{"title": "Ship SDK"}).Execute(ctx)

payload, err := client.Auth.SignIn(ctx, pantry.SignInInput{Email: email, Password: password})
obj, err := client.Storage.From("assets").Upload(ctx, "img/logo.png", bytes, pantry.UploadOpts{ContentType: "image/png"})

admin := pantry.NewServiceClient(pantry.Options{URL: projectURL, Key: SERVICE_KEY})
res, err := admin.SQL(ctx, "SELECT _id, title FROM c_tasks LIMIT 10")
```

## Notes

- Rows are `map[string]any` — collections are schemaless at the client.
- Errors are `*pantry.Error` with `Status`, `Code`, `RequestID`.
- `Update`/`Delete` with filters resolve matching rows then PATCH/DELETE one
  by one — the API has no bulk mutation (same as the JS SDK).
- `SQL` refuses locally on the anon client (service key only).
- Realtime is SSE: `client.Channel("tasks").On(...).Subscribe(ctx)` blocks
  until the context is cancelled.

See the JS SDK README (`packages/pantry-js/README.md`) for the full contract.
