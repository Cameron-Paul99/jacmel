# jacmel

Interactive social media app.

## Stack

- **Go** — backend API and server-rendered web
- **Flutter** — native mobile
- **HTMX + Go** — web and mobile web (PWA)

## Go backend

Requires Go 1.22 or newer (this repo is developed with a current Go toolchain).

```bash
go test ./...
go run ./cmd/server
```

The server listens on port `8080` by default. Override with `PORT`.

| Method | Path       | Description        |
|--------|------------|--------------------|
| GET    | `/healthz` | Liveness check     |
| GET    | `/`        | Service identifier |
