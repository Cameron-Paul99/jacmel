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

Set `MONGO_URI` to the MongoDB connection string. For a local MongoDB Community server, use `mongodb://127.0.0.1:27017/jacmel`. jacmel connects and pings MongoDB at startup, and `GET /healthz` reports whether that connection is up.

| Method | Path | Description |
|--------|------|-------------|
| GET | `/healthz` | Liveness check, including MongoDB |
| GET | `/` | Service identifier |
| GET | `/auth/providers` | Which login providers are configured |
| GET | `/auth/google/login` | Start Google login |
| GET | `/auth/google/callback` | Finish Google login and return the verified identity |
| GET | `/auth/apple/login` | Start Apple login |
| GET, POST | `/auth/apple/callback` | Finish Apple login and return the verified identity |
| POST | `/users` | Create a user from email, username, password, and birth date |

Google and Apple login call the provider authorization, token, JWKS, and Google userinfo APIs. Successful callbacks return the provider identity only.

`POST /users` accepts JSON with `email`, `username`, `password`, and `birth_date` (`YYYY-MM-DD`). The password is stored as a hash. Email and username must be unique.

Browser clients such as the Flutter web login page can call these endpoints from a local origin. jacmel allows `http` and `https` origins on `localhost`, `127.0.0.1`, and `::1`, and answers CORS preflight requests. Set `CORS_ALLOWED_ORIGINS` to a comma-separated list for any other web origin.

Set the variables in `.env.example` before using login. `GET /auth/google/login?format=json` returns the authorization URL instead of redirecting.
