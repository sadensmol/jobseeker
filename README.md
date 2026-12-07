# Jobseeker

Jobseeker reads the job sites you choose, once a day, and posts a short digest of the best new
jobs to Slack `#jobs` at 11:00 local time. It works like
[blogger](https://github.com/sadensmol/blogger): one Go program in Docker on an arm64 board (a
Jetson), a Slack bot in Socket Mode, the official agent CLIs for the language work, and CI images
with an updater on the board.

## How it works

- **Sites.** A site is a public RSS or Atom feed of job posts, or a page that links one. You manage
  the list with `/sites`. The bot never logs in to a site.
- **Daily run.** At `JOBSEEKER_DIGEST_TIME` in `JOBSEEKER_TIME_ZONE` the bot reads every active
  site and keeps the posts it has never seen. When the bot was off at that time, it posts the
  digest when it starts later that day. One digest a day, at most.
- **Screen.** An agent CLI reads each new post once. It marks scams (contact outside the site,
  unpaid tests, payment from you, template posts) and posts that do not fit your profile. It also
  pulls the rate and the client facts out of the text.
- **Client rules.** Fixed rules drop a post when its known facts look like bait: a client account
  younger than 90 days with nothing spent, a payment method that is not verified, or an hourly
  offer more than twice the rate the client pays. An unknown fact never drops a post.
- **Pick.** A second agent run ranks the rest against your profile. The bot posts a header and
  one message per pick: link, site, rate, the known client facts and one line on why it fits.
  When nothing fits, it posts "No good jobs today.". A job is posted once.
- **Votes.** React with 👍 or 👎 on a pick. Before the next digest the bot rewrites the
  `## Learned` part of your profile from the votes. Your `## My notes` stay as you wrote them.
- **Agents.** The bot starts the `claude` CLI (your Claude subscription). When it fails or answers
  badly, the bot tries the next CLI in `JOBSEEKER_BACKENDS`, such as `codex`. When all fail, the
  channel gets "Job digest failed: no agent could answer. See the logs.".

**Upwork is not supported.** An automated login that reads Upwork with your session breaks the
rule "never call Upwork's internal APIs with the user's session". `/sites add` refuses every
`upwork.com` URL. An Upwork source through the official Upwork API needs an API key from Upwork
and is a separate task.

## Run and test

- `make test` runs the tests. `make lint` runs `go vet`.
- `make run-local` runs the bot on your computer against the dev Slack app (see below). It reads
  `~/.config/jobseeker/dev.env`, keeps its data in `.scratch/dev-data` and starts `claude` and
  `codex` from your `PATH` with your own logins.
- `make build` builds `bin/jobseeker`. `make image` builds the `linux/arm64` image.
- `GET /version` prints `jobseeker <version>`; `GET /healthz` prints `ok`.

## Slack app

Make one Slack app for each running bot: two Socket Mode connections of one app share the events.
Use **Jobseeker** (`deploy/slack-manifest.yaml`) with `#jobs` on the board, and **Jobseeker dev**
(`deploy/slack-manifest-dev.yaml`) with `#jobs-dev` for `make run-local`.

1. Open https://api.slack.com/apps → **Create New App → From a manifest**, and paste the manifest.
2. **Basic Information → App-Level Tokens**: make a token with `connections:write`. This is
   `SLACK_APP_TOKEN` (`xapp-…`).
3. **Install App**: install it and copy the **Bot User OAuth Token**. This is `SLACK_BOT_TOKEN`
   (`xoxb-…`).
4. Create the channel and type `/invite @jobseeker` in it. Copy the channel ID from the channel
   details: `SLACK_CHANNEL_ID` (`C…`).
5. In your Slack profile, choose **⋮ → Copy member ID**: `SLACK_OWNER_USER_ID` (`U…`). Only this
   user's commands and votes count.

After a manifest change, paste the new manifest in **App Manifest** and reinstall the app.

## Settings

Secrets go into `~/jobseeker/.env` on the board (keys in `deploy/.env.example`) or
`~/.config/jobseeker/dev.env` for a local run (`deploy/dev.env.example`). Without all four Slack
keys the bot stays off and logs `bot is off`; `/version` still answers.

| Key | Default | Meaning |
|---|---|---|
| `SLACK_BOT_TOKEN`, `SLACK_APP_TOKEN`, `SLACK_CHANNEL_ID`, `SLACK_OWNER_USER_ID` | empty | the Slack app; the bot runs only with all four |
| `CLAUDE_CODE_OAUTH_TOKEN` | empty | a token from `claude setup-token`; needed on the board |
| `JOBSEEKER_DIGEST_TIME` | `11:00` | time of the daily digest |
| `JOBSEEKER_TIME_ZONE` | `Asia/Tbilisi` | IANA time zone of the digest time |
| `JOBSEEKER_DIGEST_SIZE` | `5` | most picks in one digest |
| `JOBSEEKER_BACKENDS` | `claude,codex` | agent CLIs in the order they are tried; `codex-oss` too |
| `JOBSEEKER_HOURLY_ONLY` | `false` | `true` drops fixed-price, salaried and unknown-rate posts |
| `JOBSEEKER_MIN_HOURLY_RATE` | `0` | drops hourly posts whose top rate is lower; `0` is off |
| `JOBSEEKER_JOB_TIMEOUT` | `15m` | longest run of one agent CLI |
| `JOBSEEKER_LOCAL_MODEL`, `JOBSEEKER_OLLAMA_URL` | empty | Ollama model and address for `codex-oss` |
| `JOBSEEKER_LOG_LEVEL` | `info` | `debug` for more detail |
| `JOBSEEKER_HTTP_ADDR` | `:8080` | address of the version and health endpoints |

Check key names only, never values: `cut -d= -f1 ~/jobseeker/.env`.

## Sites and profile

- `/sites list`, `/sites add <feed url>`, `/sites remove <id|url>`, `/sites pause <id|url>`,
  `/sites resume <id|url>`. Answers are visible only to you. A paused site is not read.
- `jobseeker profile show` prints your profile. `jobseeker profile set-notes <file|->` replaces
  your `## My notes`: your skills, stack, rates and the work you want. On the board:
  `ssh <board> 'timeout 30 docker exec -i jobseeker jobseeker profile set-notes -' < notes.md`.

## Deploy

1. CI (`.github/workflows/ci.yml`) tests every push. On `main` it builds the image
   `ghcr.io/sadensmol/jobseeker:latest` and `:sha-<short sha>`. The image holds the `claude` and
   `codex` CLIs. The bot runs as root and starts the agents as user `jobseeker` (uid 1000), so an
   agent cannot read the Slack tokens.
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

- `~/jobseeker/.env` (mode 600): the Slack keys and `CLAUDE_CODE_OAUTH_TOKEN`, read by compose.
- `~/jobseeker/codex/` (mode 700): a Codex login for the board only. Make it on your computer with
  `CODEX_HOME=<folder> codex login -c 'cli_auth_credentials_store="file"'` and copy `auth.json`
  over SSH through stdin. Codex renews its token there, so do not share this login with your
  computer. The folder and `auth.json` must belong to uid 1000.
- `~/jobseeker/secrets/` (mode 700, files mode 600): kept for site logins later. The container
  mounts it read-only at `/secrets`; v1 reads no site with a login.
