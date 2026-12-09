FROM golang:1.27.3 AS build
ARG TAG=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w -X main.version=${TAG}" -o /out/jobseeker ./cmd/jobseeker

# Upwork lets this headless browser through its bot check for `upwork search`; Debian's
# chromium package is blocked. The Upwork login runs Google's normal Chrome on Xvfb instead.
FROM chromedp/headless-shell:159.0.8154.59
SHELL ["/bin/bash", "-o", "pipefail", "-c"]
ARG UID=1000
ARG CLAUDE_VERSION=2.1.318
ARG CODEX_VERSION=0.169.0
ARG CLOUDFLARED_VERSION=2026.11.2
ARG CLOUDFLARED_SHA256=04a7b7f08bce85d56b26ffe1fdbfbb21a074495a363d16f0783c40e25b5c5281
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl \
 && curl -fsSL https://dl.google.com/linux/linux_signing_key.pub -o /usr/share/keyrings/google-chrome.asc \
 && echo "deb [arch=arm64 signed-by=/usr/share/keyrings/google-chrome.asc] https://dl.google.com/linux/chrome/deb/ stable main" \
    > /etc/apt/sources.list.d/google-chrome.list \
 && apt-get update \
 && apt-get install -y --no-install-recommends google-chrome-stable xvfb xauth \
 && rm -rf /var/lib/apt/lists/* \
 && curl -fsSL -o /usr/local/bin/cloudflared \
    "https://github.com/cloudflare/cloudflared/releases/download/${CLOUDFLARED_VERSION}/cloudflared-linux-arm64" \
 && echo "${CLOUDFLARED_SHA256}  /usr/local/bin/cloudflared" | sha256sum -c - \
 && chmod 0755 /usr/local/bin/cloudflared \
 && useradd --uid ${UID} --create-home --home-dir /home/jobseeker --shell /bin/sh jobseeker \
 && useradd --system --create-home --home-dir /home/browser --shell /usr/sbin/nologin browser \
 && useradd --system --create-home --home-dir /home/tunnel --shell /usr/sbin/nologin tunnel \
 && curl -fsSL "https://github.com/openai/codex/releases/download/rust-v${CODEX_VERSION}/codex-aarch64-unknown-linux-musl.tar.gz" \
    | tar -xz -C /usr/local/bin \
 && mv /usr/local/bin/codex-aarch64-unknown-linux-musl /usr/local/bin/codex \
 && chmod 0755 /usr/local/bin/codex
USER jobseeker
RUN curl -fsSL https://claude.ai/install.sh | bash -s ${CLAUDE_VERSION}
USER root
COPY --from=build /out/jobseeker /usr/local/bin/jobseeker
# The bot runs as root and starts the agents as jobseeker, so an agent cannot read
# the bot's environment (the Slack tokens) or the database in /data.
# The jobs folder is root's and outside the agent home: the agent cannot rename or replace a job.
# `upwork search` and the Upwork login run Chrome as browser: Chrome's sandbox does not run as
# root, and the agents must not reach the Upwork cookies. The login's quick tunnel runs as tunnel,
# without the bot's environment.
RUN install -d -m 0700 /data \
 && install -d -m 0711 /var/lib/jobseeker /var/lib/jobseeker/jobs \
 && install -d -m 0755 /app/agent \
 && install -d -m 0700 -o jobseeker -g jobseeker /home/jobseeker/.codex
# jobseeker owns its home: root's PATH and entrypoint never point into it, so the agent cannot plant a program
# that root runs. The bot starts claude by its full path, as jobseeker.
ENV JOBSEEKER_HTTP_ADDR=:8080 JOBSEEKER_DATA_DIR=/data JOBSEEKER_JOBS_DIR=/var/lib/jobseeker/jobs \
    JOBSEEKER_AGENT_USER=jobseeker JOBSEEKER_AGENT_DIR=/app/agent JOBSEEKER_CLAUDE_BIN=/home/jobseeker/.local/bin/claude \
    JOBSEEKER_LOGIN_CHROME=/usr/bin/google-chrome-stable JOBSEEKER_CLOUDFLARED=/usr/local/bin/cloudflared
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/jobseeker"]
CMD ["serve"]
