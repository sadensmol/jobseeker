# Jobseeker

## Product

- Jobseeker reads the job sites the owner chooses once a day and posts a short digest of the best new jobs to Slack `#jobs`.
- One Go program in Docker on an arm64 board (a Jetson), a Slack bot in Socket Mode, the official agent CLIs for the language work.

## Sites

- A digest site is a public page read without a login; the bot never logs in to a digest site.
- Upwork is never a digest site; `/sites add` refuses every `upwork.com` URL, and nothing calls Upwork's internal APIs.

## Agents

- The agents read untrusted job text; they get no tools and never see the Slack tokens or the Upwork login.

## Secrets

- Secrets never go into git; they stay on the board only.
