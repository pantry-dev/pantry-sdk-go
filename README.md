# pantry-go

Official Go client for Pantry projects (database, auth, storage, realtime).
Standard library only — no third-party dependencies.

## Project URL

URL project berbentuk:

```text
https://pantry.example.com/v1/projects/<projectID>
```

Bisa juga origin telanjang dengan `pantry.Options{URL: origin, ProjectID: "prj_…"}`.

## Dua jenis client

- `pantry.NewClient(pantry.Options{URL, Key: anonKey})` untuk aplikasi publik.
  Anon key boleh terekspos; policy server tetap menentukan akses.
- `pantry.NewServiceClient(pantry.Options{URL, Key: serviceKey})` hanya untuk
  server tepercaya. Service key melewati policy dan membuka `SQL()`.
  Jangan pernah dikirim ke browser/mobile publik/repo.

Kirim token end-user lewat `Options.AccessToken` (string atau `func() string`),
atau panggil `Auth.Refresh(ctx, refreshToken)`. Callback `OnToken` dipanggil
setelah sign-in/sign-up/refresh.

## Install

```bash
go get github.com/shifyannnn/pantry-go
```

## Quickstart

```go
client := pantry.NewClient(pantry.Options{
    URL: "https://pantry.example.com/v1/projects/prj_…",
    Key: ANON_KEY,
})

rows, err := client.From("tasks").Eq("done", false).Order("title", true).Limit(10).Execute(ctx)
_, err = client.From("tasks").Insert(map[string]any{"title": "Ship SDK", "done": false}).Execute(ctx)

payload, err := client.Auth.SignIn(ctx, pantry.SignInInput{Email: email, Password: password})
obj, err := client.Storage.From("assets").Upload(ctx, "img/logo.png", data, pantry.UploadOpts{ContentType: "image/png"})

admin := pantry.NewServiceClient(pantry.Options{URL: projectURL, Key: SERVICE_KEY})
res, err := admin.SQL(ctx, "SELECT _id, title FROM c_tasks LIMIT 10")
```

## Database

`client.From("tasks")` membuat query builder. Semua operasi menerima
`context.Context` di titik eksekusi.

```go
// Baca
rows, err := client.From("tasks").Eq("status", "active").Limit(25).Execute(ctx)
rows, err = client.From("tasks").Order("title", false).Execute(ctx)
row, err := client.From("tasks").ByID(ctx, "rec_…")   // langsung eksekusi

// Tulis
created, err := client.From("tasks").Insert(map[string]any{"title": "Baru"}).Execute(ctx)
updated, err := client.From("tasks").Update(map[string]any{"done": true}).Eq("title", "Baru").Execute(ctx)
_, err = client.From("tasks").Delete().Eq("done", true).Execute(ctx)
```

Filter: `Eq`, `Neq`, `Gt`, `Gte`, `Lt`, `Lte`, `Like`, `ILike`, `In`,
`Is`, `IsNot`. Pengurutan: `Order(field, ascending bool)`.

Batasan:

- Nama collection/field harus ada di schema Pantry; field tak dikenal → 422.
- `_id`, `_created_at`, `_updated_at` read-only.
- `Update`/`Delete` ber-filter mengambil row yang cocok lalu PATCH/DELETE satu
  per satu — API tidak punya bulk mutation.
- Rows adalah `pantry.Row` = `map[string]any`.
- `Insert` dengan slice membuat satu row per POST, berurutan; kegagalan di
  tengah meninggalkan row sebelumnya tersimpan.
- `Count(ctx)` terminal mengembalikan total server untuk filter saat ini;
  `ExecuteList` mengembalikan envelope penuh (`Items`/`Total`/…).
- Tidak ada `Upsert`: API tidak menyediakan endpoint upsert.

Policy server tetap berlaku: tanpa grant tetap 401/403, row filter di server.

## Schema & permissions (service client)

Method bertipe untuk schema dan grant collection (server menolak anon key):

```go
service.CreateCollection(ctx, "notes", []pantry.Field{{Name: "body", Type: "string", Required: true}})
service.AddField(ctx, "notes", pantry.Field{Name: "pinned", Type: "boolean"})
collections, _ := service.ListCollections(ctx)
service.SetPermissions(ctx, "notes", pantry.PermissionInput{
    SubjectType: "anon", Actions: []string{"read"}, // Using/Check opsional
})
service.DeletePermissions(ctx, "notes", "anon", "") // subject_id tersimpan "*"
service.DeleteCollection(ctx, "notes")
```

Filter builder menggabungkan semua kondisi dengan AND, atau OR setelah
`.Or()`. API hanya punya satu grup datar (tanpa AND/OR campuran).

## SQL read-only untuk service client

```go
admin := pantry.NewServiceClient(pantry.Options{URL: projectURL, Key: SERVICE_KEY})
res, err := admin.SQL(ctx, "SELECT _id, title FROM c_tasks LIMIT 10")
// res.Columns, res.Rows, res.Total
```

- Hanya satu `SELECT` / `WITH ... SELECT`, read-only.
- Client anon menolak `SQL()` secara lokal (tanpa round trip).

## Auth

```go
payload, err := client.Auth.SignUp(ctx, pantry.SignUpInput{
    Email: "a@example.com", Password: "password-123", Name: "A", Metadata: map[string]any{"plan": "free"},
})
payload, err = client.Auth.SignIn(ctx, pantry.SignInInput{Email: email, Password: password})
user, err := client.Auth.GetUser(ctx)
err = client.Auth.SignOut(ctx)
payload, err = client.Auth.Refresh(ctx, payload.RefreshToken)
err = client.Auth.RequestPasswordReset(ctx, email)
err = client.Auth.ResetPassword(ctx, token, newPassword)
err = client.Auth.ChangePassword(ctx, currentPassword, newPassword)
user, err = client.Auth.VerifyEmail(ctx, token)
err = client.Auth.ResendVerification(ctx, email)
err = client.Auth.RequestMagicLink(ctx, email)
payload, err = client.Auth.MagicLink(ctx, token)
providers, err := client.Auth.Providers(ctx)
startURL := client.Auth.OAuthStartURL("github") // redirect browser ke sini
```

## Storage

```go
bucket := client.Storage.From("assets")
view, err := bucket.List(ctx, "images/", 50, 0)
obj, err := bucket.Upload(ctx, "images/2026/logo.png", data, pantry.UploadOpts{ContentType: "image/png"})
err = bucket.Remove(ctx, "images/2026/logo.png")
obj, err = bucket.Move(ctx, "images/a.png", "images/b.png")
signed, err := bucket.SignedURL(ctx, "images/2026/logo.png", 3600)
bytes, err := bucket.Download(ctx, "images/2026/logo.png")

buckets, err := client.Storage.ListBuckets(ctx)
created, err := client.Storage.CreateBucket(ctx, "assets", pantry.CreateBucketOpts{MaxFileMB: &mb})
```

- Upload adalah file mentah ke path object; ada juga `UploadReader` untuk `io.Reader`.
- Bucket `public` mengizinkan read publik; write/delete tetap butuh grant.
- `SignedURL` mengembalikan `pantry.SignedURL{SignedURL, Path, ExpiresAt}`.

## Realtime

```go
ch := client.Channel("tasks-live")
ch.On(pantry.ChannelFilter{Event: "INSERT", Table: "tasks"}, func(p pantry.PostgresChange) {
    log.Println(p.Table, p.Record)
})
err := ch.Subscribe(ctx) // blocking sampai ctx dibatalkan / stream tutup
```

Realtime berbasis SSE, process-local, tanpa replay setelah reconnect. Ambil
ulang data via query bila koneksi putus.

## Errors

Semua error adalah `*pantry.Error` dengan field `Status`, `Code`, `RequestID`,
`Message`:

- `401` credential kurang; `403` policy/IP/scope menolak;
- `404` tidak ditemukan/sengaja disembunyikan; `409` konflik unik/nama;
- `422` body/query tidak valid; `429` rate limit.

## API notes

- Semua operasi blocking menerima `context.Context`; gunakan timeout sesuai kebutuhan.
- Rows adalah map, bukan struct — schema tetap sumber kebenaran di server.
- Jangan pakai service client di kode yang dikirim ke pengguna.

Kontrak perilaku lengkap ada di `packages/pantry-js/README.md`.
