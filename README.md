# jacmel

Interactive social media app.

## Stack

- **Go** — backend

## Go backend

Requires Go 1.22 or newer (this repo is developed with a current Go toolchain). The HTTP server uses [Gin](https://github.com/gin-gonic/gin).

```bash
go test ./...
go run ./cmd/server
```

The server listens on port `8080` by default. Override with `PORT`.

| Method | Path       | Description        |
|--------|------------|--------------------|
| GET    | `/healthz` | Liveness check     |
| GET    | `/`        | Service identifier |
