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
| POST | `/auth/login` | Sign in with a username or email, and a password |
| POST | `/users/profile` | Set a user's username, birth date, or both |
| POST | `/permissions/camera` | Ask a user for device camera permission |
| POST | `/permissions/audio` | Ask a user for device audio permission |
| POST | `/permissions/notifications` | Ask a user for permission to send notifications |
| POST | `/permissions/location` | Ask a user for device location permission |
| POST | `/adventures` | Create an adventure that stories can continue |
| POST | `/stories` | Create a standalone story or a story in an adventure |
| GET | `/stories/:id` | Reload a story, including its videos and choices |
| POST | `/stories/:id/videos` | Add a video to a story |
| GET | `/stories/:id/videos/:videoID` | Play a stored video |
| PUT | `/stories/:id/videos/:videoID` | Replace a video in a story |
| DELETE | `/stories/:id/videos/:videoID` | Delete a video that no choice uses |
| POST | `/stories/:id/choices` | Add a choice or quick time event to a video in a story |
| PUT | `/stories/:id/choices/:choiceID` | Edit a saved choice or quick time event |

Google and Apple login call the provider authorization, token, JWKS, and Google userinfo APIs. A successful callback creates or updates the user with the details those APIs return: provider subject, email, email verification, name, and for Google also given name, family name, picture, and locale. Apple also saves the private-email flag and the name sent on the first authorization. Username, password, and birth date stay unset until they are added later. The callback JSON includes `provider` and `subject`.

`POST /users` accepts JSON with `email`, `username`, `password`, and `birth_date` (`YYYY-MM-DD`). The password must be at least 8 characters and at most 72 bytes, and it is stored as a hash. Email and username must be unique. The request body is limited to 4 KiB. Password signup does not verify email, so a Google or Apple login is not attached to that account. A provider login is linked by email only when the existing account already has that email verified, and only when the account is not already bound to a different subject for the same provider. Only a verified provider email is stored.

`POST /auth/login` accepts JSON with `password` and either `login`, `email`, or `username`. A successful sign-in returns the user. The response does not include the password hash, and it does not issue a session.

`POST /users/profile` accepts JSON with `id` and `username`, `birth_date` (`YYYY-MM-DD`), or both. It returns the updated user. A field left out stays unchanged. Username rules match signup, and a username already in use returns 409. This endpoint uses the user id from signup or login because a session is not issued yet.

`POST /permissions/camera`, `POST /permissions/audio`, `POST /permissions/notifications`, and `POST /permissions/location` each accept JSON with `id`. They record that jacmel asked that user for the matching device permission and return `ask: true` with a message for the client. The phone or browser still shows the system permission dialog; the backend cannot grant camera, microphone, notification, or location access itself. These endpoints use the user id because a session is not issued yet. A later request for the same permission updates the saved request time. Other saved permissions stay unchanged.

A story is a branching set of videos. A story can stand alone, or belong to an adventure so a later story continues it and the earlier choices carry over. `POST /adventures` accepts JSON with `creator_id` and `title`. `POST /stories` accepts JSON with `creator_id`, a required `title`, and either `standalone: true` or an `adventure_id`. A later story in the same adventure can set `previous_story_id` so choices from that earlier story carry over. `GET /stories/:id` returns the stored story so a later visit can reopen it. That public response leaves out `creator_id`, because that id is the write credential for story edits, profile updates, and permission requests. `POST /stories/:id/videos` is a multipart upload with `creator_id` and a `video` file. The server reads the duration with `ffprobe` and requires a video stream. Every uploaded video in one story combined must stay within 5 minutes, including unused branches, so one path can be shorter than 5 minutes while the story is already at the limit. The first video becomes the start of the story. Send `start=true` to make a later upload the start. `GET /stories/:id/videos/:videoID` streams that stored file. `PUT /stories/:id/videos/:videoID` replaces the file and keeps the video id. The replacement is rejected when the story would pass 5 minutes, or when a saved choice no longer fits the new duration. `DELETE /stories/:id/videos/:videoID?creator_id=` removes a video that no choice sits on or points to. `POST /stories/:id/choices` accepts JSON with `creator_id`, `video_id`, `at_ms`, `kind` (`choice` or `quick_time`), and at least two `options`. Each option has a `label` of up to 40 characters and a `next_video_id` that is already in the same story, so the next videos must be uploaded before the choice can be saved. `at_ms` is the time in that video when the decision appears. A prompt can be up to 140 characters. A quick time event also needs `window_ms` and exactly one option marked `miss: true`, because a missed quick time event is stored as a choice. `PUT /stories/:id/choices/:choiceID` uses the same JSON body and replaces that saved decision. These endpoints identify the creator by `creator_id` because a session is not issued yet. Reloading a story and playing a video do not require `creator_id`, and the reload response does not include it. Video uploads are limited to 100 MiB. `ffprobe` must be installed to accept uploads. Recording on iPhone and Android still needs camera and microphone permission from the phone; the permission endpoints only record that jacmel asked.

Browser clients such as the Flutter web login page can call these endpoints from a local origin. jacmel allows `http` and `https` origins on `localhost`, `127.0.0.1`, and `::1`, and answers CORS preflight requests. Set `CORS_ALLOWED_ORIGINS` to a comma-separated list for any other web origin.

Set the variables in `.env.example` before using login. `GET /auth/google/login?format=json` returns the authorization URL instead of redirecting.
