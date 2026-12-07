# Jobseeker

Jobseeker reads the job sites you choose, once a day, and posts a short summary of new jobs
to Slack every morning. It works like [blogger](https://github.com/sadensmol/blogger): one
Go program in Docker on an arm64 board (a Jetson), updated from CI images.

This is the project skeleton. It runs, answers `/version` and `/healthz`, and deploys. The
job search and the daily summary are the first features (Linear project `jobseeker`).

## Run and test

- `make test` runs the tests. `make lint` runs `go vet`.
- `make run-local` starts the service on `:8080`. `curl localhost:8080/version` prints
  `jobseeker <version>`.
- `make build` builds `bin/jobseeker`. `make image` builds the `linux/arm64` image.

Settings come from the environment:

| Key | Default | Meaning |
|---|---|---|
| `JOBSEEKER_HTTP_ADDR` | `:8080` | Address of the version and health endpoints |

## Deploy

1. CI (`.github/workflows/ci.yml`) tests every push. On `main` it builds the image
   `ghcr.io/sadensmol/jobseeker:latest` and `:sha-<short sha>`.
2. The board runs `deploy/compose.yaml` from `~/jobseeker`. Its `updater` container pulls
   `:latest` every 5 minutes and restarts `jobseeker` when the image changes. Write a tag
   into `~/jobseeker/image.tag` to pin the board to it.
3. `make deploy-ci` copies the deploy files to the board and starts the stack. It reads
   the board as `<user>@<host>` from `~/.config/jobseeker/board-host`. The board must be
   logged in to `ghcr.io` with a token that has `read:packages`.
4. The board publishes `/version` on port `18110`. A merge is live when
   `curl http://<board>:18110/version` prints `jobseeker sha-<short sha>`.

## Secrets

Secrets never go into git. They stay on the board only:

- `~/jobseeker/.env` (mode 600): the bot's tokens, read by compose. See
  `deploy/.env.example` for the keys.
- `~/jobseeker/secrets/` (mode 700, files mode 600): site logins and saved browser
  sessions. The container mounts it read-only at `/secrets`.

Check key names only, never values: `cut -d= -f1 ~/jobseeker/.env`.
