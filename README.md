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
| `JOBSEEKER_UPWORK_QUERIES` | none, required for `upwork search` | Comma-separated Upwork search queries |
| `JOBSEEKER_UPWORK_LOGIN_FILE` | `/secrets/upwork-session.json` | The Upwork login that `make upwork-login` copies to the board |
| `JOBSEEKER_UPWORK_CACHE_FILE` | `/data/upwork-session.json` | Upwork's refreshed cookies after each good search |
| `JOBSEEKER_CHROME` | `/headless-shell/headless-shell` | The headless browser of the image; empty searches `PATH` |

## Upwork

`jobseeker upwork search` opens the newest-first Upwork job search for each query in a
headless browser, with the owner's Upwork login. It prints each job once, as one JSON line:
`docker exec jobseeker jobseeker upwork search`. It never uses Upwork's internal APIs, and
it waits 5 seconds between pages.

The owner logs in himself; jobseeker never sees the password:

1. Run `make upwork-login` on your computer (it needs Chrome and Go). A browser window
   opens on the Upwork login page. Log in, with your code when Upwork asks.
2. When Upwork shows a logged-in page, the command saves the Upwork cookies, copies them to
   `~/jobseeker/secrets/upwork-session.json` on the board (mode 600) and deletes the local
   copy. The board user must be uid 1000, like the container user.
3. After each good search, jobseeker keeps Upwork's refreshed cookies in
   `/data/upwork-session.json`. The newer of the two files wins.

When the login expires, the search ends with exit code 1 and asks for `make upwork-login`.
Run it again. The image is built on `chromedp/headless-shell`, because Upwork's bot check
blocks Debian's `chromium` package.

Chrome runs with its sandbox on. The sandbox needs user namespaces, which Docker's default
seccomp profile blocks. `deploy/chrome-seccomp.json` is Docker's default profile plus
`clone`, `setns` and `unshare`; `deploy/compose.yaml` loads it. Without it, Chrome stops
with "No usable sandbox".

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
  sessions, such as `upwork-session.json`. The container mounts it read-only at `/secrets`.
  The Upwork cookies give full access to the Upwork account: never copy them anywhere else.

Check key names only, never values: `cut -d= -f1 ~/jobseeker/.env`.
