# Jobseeker

## Product

- Jobseeker reads the job sites the owner chooses once a day and posts a short digest of the best new jobs to Slack `#jobs`.
- One Go program in Docker on an arm64 board (a Jetson), a Slack bot in Socket Mode, the official agent CLIs for the language work.
- Jobseeker works like Blogger (one Go bot in Docker on the board, Slack Socket Mode, agent CLIs); new features copy Blogger's shape.
- A job is posted to the channel once, by the daily digest or by the on-demand command.
- `/jobseeker-show` posts at most 10 jobs.

## Slack

- Jobseeker slash commands carry the `jobseeker-` prefix (`/jobseeker-show`): Slack sends a shared command name to the app installed last; `/sites` and `/upwork` predate this rule.
- Commands answer only the owner, privately; jobs go to the jobs channel.

## Sites

- A digest site is a public page read without a login; the bot never logs in to a digest site.
- Upwork is never a digest site; `/sites add` refuses every `upwork.com` URL, and nothing calls Upwork's internal APIs.

## Agents

- The agents read untrusted job text; they get no tools and never see the Slack tokens or the Upwork login.

## Secrets

- Secrets never go into git; they stay on the board only.

## Tests

- Keep useful tests in feature files, not ticket-specific or QA-round files.
- Assess each pruning candidate against a named defect; distinguish real kill checks from structural audits.
- Preserve authentication, input validation, state integrity, and staging or production regression protection.
- Record each deleted test's reason and restore revision in the pull request.
