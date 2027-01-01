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

| Method | Path | Description |
|--------|------|-------------|
| GET | `/healthz` | Liveness check |
| GET | `/` | Service identifier |
| GET | `/auth/providers` | Which login providers are configured |
| GET | `/auth/google/login` | Start Google login |
| GET | `/auth/google/callback` | Finish Google login and return the verified identity |
| GET | `/auth/apple/login` | Start Apple login |
| GET, POST | `/auth/apple/callback` | Finish Apple login and return the verified identity |

Google and Apple login call the provider authorization, token, JWKS, and Google userinfo APIs. Successful callbacks return the provider identity only. Account creation is not part of this flow.

Set the variables in `.env.example` before using login. `GET /auth/google/login?format=json` returns the authorization URL instead of redirecting.
