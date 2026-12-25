# Jobseeker

Jobseeker reads the job sites you choose, once a day, and posts a short digest of the best new
jobs to Slack `#jobs` at 11:00 local time. It works like
[blogger](https://github.com/sadensmol/blogger): one Go program in Docker on an arm64 board (a
Jetson), a Slack bot in Socket Mode, the official agent CLIs for the language work, and CI images
with an updater on the board.

## How it works

- **Sites.** A site is a public RSS or Atom feed of job posts, or a page that links one. You manage
  the list with `/sites`. The bot never logs in to a site. One page without a feed is also a
  site: the EchoJobs AI gigs page (section *EchoJobs AI gigs*).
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
- **On demand.** Type `/jobseeker-show` in `#jobs` for a digest now. It runs the same steps
  and posts at most 10 picks under a "Jobs now" header. It never posts a job that a digest
  posted before. It does not count as the day's digest: the 11:00 digest still runs. Only one
  digest runs at a time, so a `/jobseeker-show` during a digest answers that one is running.
- **Votes.** React with 👍 or 👎 on a pick. Before the next digest the bot rewrites the
  `## Learned` part of your profile from the votes. Your `## My notes` stay as you wrote them.
- **Agents.** The bot starts the `claude` CLI (your Claude subscription). When it fails or answers
  badly, the bot tries the next CLI in `JOBSEEKER_BACKENDS`, such as `codex`. When all fail, the
  channel gets "Job digest failed: no agent could answer. See the logs.".

**Upwork is not a digest site.** The digest never reads Upwork, and `/sites add` refuses every
`upwork.com` URL. The separate command `jobseeker upwork search` reads the normal Upwork job
search with the owner's own login and never calls Upwork's internal APIs (section Upwork).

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

Slack command names are shared by all apps of a workspace, and Slack sends a shared name to the
app installed last, in every channel. So every Jobseeker command carries the `jobseeker-`
prefix, like `/jobseeker-show`. Blogger's `/show` belongs to Blogger: typed in `#jobs`, it
reaches Blogger, not Jobseeker.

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
| `JOBSEEKER_UPWORK_QUERIES` | none, required for `upwork search` | Comma-separated Upwork search queries |
| `JOBSEEKER_UPWORK_LOGIN_FILE` | `/secrets/upwork-session.json`; the board sets `/data/upwork-login.json` | The Upwork login that `/upwork connect` or `upwork import` writes |
| `JOBSEEKER_CLOUDFLARED` | empty: no tunnel; the image sets `/usr/local/bin/cloudflared` | The program that opens a quick tunnel to the Upwork login page for each login |
| `JOBSEEKER_LOGIN_CHROME` | `/usr/bin/google-chrome-stable` | The normal Chrome that the Upwork login shows on a virtual screen (Xvfb) |
| `JOBSEEKER_UPWORK_LOGIN_URL` | empty | Only for your own https proxy in front of the login page; set it or the tunnel, not both |
| `JOBSEEKER_UPWORK_LOGIN_ADDR` | `:8081` | Address of the Upwork login page; the tunnel reaches it at `127.0.0.1` in the container |
| `JOBSEEKER_UPWORK_CACHE_FILE` | `/data/upwork-session.json` | Upwork's refreshed cookies after each good search |
| `JOBSEEKER_CHROME` | `/headless-shell/headless-shell` | The headless browser of the image; empty searches `PATH` |

Check key names only, never values: `cut -d= -f1 ~/jobseeker/.env`.

## Upwork

`jobseeker upwork search` opens the newest-first Upwork job search for each query in a
headless browser, with the owner's Upwork login. It prints each job once, as one JSON line:
`docker exec jobseeker jobseeker upwork search`. It never uses Upwork's internal APIs, and
it waits 5 seconds between pages. The digest does not use it. `jobseeker upwork import <file>`
installs a login exported from a browser (see *Import a login from your own browser*).

The owner logs in himself from Slack; jobseeker never sees the password:

1. Type `/upwork connect` in Slack. The bot answers only you that a link is on its way. It
   opens a Cloudflare quick tunnel to its login page, and within a minute it sends you, privately,
   a link on a new `https://<random name>.trycloudflare.com` address. The link works once and
   expires in 10 minutes. It opens on any phone or computer, with no setup.
2. Open the link and press **Start**. The bot starts a virtual screen (Xvfb) on the board and a
   normal Google Chrome window on it, on the Upwork login page. The page shows that window live.
   Tap a field, type in the box at the bottom and press **Send**; the buttons send Enter, Tab and
   the other keys.
3. When Upwork shows a logged-in page, jobseeker saves the Upwork cookies to
   `/data/upwork-login.json` (root only, mode 600), closes Chrome, the screen and the tunnel,
   and answers "Upwork is connected." The agents run as `jobseeker` and cannot read `/data`.
   Without a login in 10 minutes it closes everything and asks you to run `/upwork connect` again.
4. After each good search, jobseeker keeps Upwork's refreshed cookies in
   `/data/upwork-session.json`. The newer of the two files wins.

A newer `/upwork connect` ends the older login, its link and its tunnel. When the tunnel does
not open, the bot answers "Cannot open the Upwork login link. See the logs."; try again later.
When the login expires, the search ends with exit code 1 and posts "Upwork needs a new login:
run /upwork connect." to the channel.

Each login has its own tunnel, which is public only while that login runs. Cloudflare ends the
tunnel's TLS, so what you type passes through Cloudflare's servers. The tunnel program runs as
the user `tunnel`, without the bot's tokens. The virtual screen takes no network connections,
and only the user `browser` holds its key. After a manifest change, paste the new manifest in
**App Manifest** and reinstall the Slack app, so it knows `/upwork`.

### Import a login from your own browser (MUST FOLLOW when Cloudflare blocks the board)

Cloudflare's bot check blocks the board's browser: the `/upwork connect` login window shows
"Verification failed", and even with a valid login the `headless-shell` search is sent to a
challenge. The board browser is fingerprinted as a bot, so the tunnel login above is not
reliable. The reliable way to connect is to take the session from a browser that is already
logged in to Upwork as a person:

1. Log in to Upwork in your own browser, so you pass Cloudflare as a human.
2. Export that tab's Upwork cookies as a session file, the `Session` shape
   (`{"saved_at": "<RFC3339>", "cookies": [{"name","value","domain","path","secure","http_only","expires"}]}`).
   Keep the `.upwork.com` cookies; the Cloudflare cookies (`cf_clearance`, `__cf_bm`,
   `_cfuvid`) are dropped on import, so they may stay in.
3. Install it on the board:
   `docker exec -i jobseeker jobseeker upwork import /dev/stdin < session.json`
   (or copy the file in and pass its path). It keeps only the Upwork cookies and writes
   `/data/upwork-login.json` (root only, mode 600). No board browser, no tunnel, no Cloudflare.

The session's own cookies carry the auth; its Cloudflare clearance is not copied and would
not transfer anyway, so the board's `headless-shell` search can still hit Cloudflare. Making
that search pass reliably is a separate, open problem (the board browser's fingerprint).

`jobseeker upwork login <file>` instead opens a visible browser on your computer and writes
the login to `<file>`, which you then `import`.

The search runs on `chromedp/headless-shell`, because Upwork's bot check blocks Debian's
`chromium` package. The login uses Google Chrome for arm64 from Google's package repository.

Chrome runs with its sandbox on, as the user `browser`: never as root and never as the agent
user. The sandbox needs user namespaces, which Docker's default seccomp profile blocks.
`deploy/chrome-seccomp.json` is Docker's default profile plus `clone`, `setns` and `unshare`;
`deploy/compose.yaml` loads it. Without it, Chrome stops with "No usable sandbox".

## Sites and profile

- `/jobseeker-show` (owner only, in `#jobs` only) posts up to 10 current picks to the channel.
  Text after the command is ignored. In another channel it answers "Use /jobseeker-show in
  #jobs". When no site is active, nothing fits or no agent answers, only you get one private
  line, and the channel gets nothing.
- `/sites list`, `/sites add <feed url>`, `/sites remove <id|url>`, `/sites pause <id|url>`,
  `/sites resume <id|url>`. Answers are visible only to you. A paused site is not read.
- `jobseeker profile show` prints your profile. `jobseeker profile set-notes <file|->` replaces
  your `## My notes`: your skills, stack, rates and the work you want. On the board:
  `ssh <board> 'timeout 30 docker exec -i jobseeker jobseeker profile set-notes -' < notes.md`.

### EchoJobs AI gigs

`/sites add https://echojobs.io/ai-gigs` adds the EchoJobs list of paid AI gigs, a page with no
feed. The bot reads the hand-picked roles at the top of the page and the full list of gigs that
the page carries in its built-in data, not only the rows it shows. Each gig is one post: its
EchoJobs link, its title, and the company, the field or place, the pay and, for a hand-picked
role, its description. A gig has no date. The first read brings about a thousand gigs, and the
digest screens at most 100 new posts a day, so most of that first batch is never screened.

echojobs.io sends automated readers a Vercel bot challenge (HTTP 429). While it does, `/sites add`
answers "Cannot add <url>: the site blocks automated reading." and the daily run logs the site
and skips it. The bot does not try to pass the challenge.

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
- The Upwork login is not in `secrets/`: `/upwork connect` writes it into the data volume
  (section Upwork), where the agents cannot read it.
