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
| GET | `/auth/google/callback` | Finish Google login, save the user, and return the stored record |
| GET | `/auth/apple/login` | Start Apple login |
| GET, POST | `/auth/apple/callback` | Finish Apple login, save the user, and return the stored record |
| POST | `/users` | Create a user from email, username, password, and birth date |

Google and Apple login call the provider authorization, token, JWKS, and Google userinfo APIs. A successful callback creates or updates the user with the details those APIs return: provider subject, email, email verification, name, and for Google also given name, family name, picture, and locale. Apple also saves the private-email flag and the name sent on the first authorization. Username, password, and birth date stay unset until they are added later. The callback JSON includes `provider` and `subject`.

`POST /users` accepts JSON with `email`, `username`, `password`, and `birth_date` (`YYYY-MM-DD`). The password must be at least 8 characters and at most 72 bytes, and it is stored as a hash. Email and username must be unique. The request body is limited to 4 KiB. A later Google or Apple login with the same verified email is saved on that user.

Browser clients such as the Flutter web login page can call these endpoints from a local origin. jacmel allows `http` and `https` origins on `localhost`, `127.0.0.1`, and `::1`, and answers CORS preflight requests. Set `CORS_ALLOWED_ORIGINS` to a comma-separated list for any other web origin.

Set the variables in `.env.example` before using login. `GET /auth/google/login?format=json` returns the authorization URL instead of redirecting.
