# Jobseeker

Jobseeker reads the job sites the owner chooses, screens the new posts with an agent CLI, and
posts the best jobs to Slack `#jobs`: a daily digest at 11:00 local time and a digest on demand.
The owner votes with 👍/👎, and the votes teach the profile. See `README.md` for setup and use.

## Product

- Jobseeker works like Blogger (one Go bot in Docker on the board, Slack Socket Mode, agent CLIs); new features copy Blogger's shape.
- A job is posted to the channel once, by the daily digest or by the on-demand command.
- `/jobseeker-show` posts at most 10 jobs.

## Slack

- Jobseeker slash commands carry the `jobseeker-` prefix (`/jobseeker-show`): Slack sends a shared command name to the app installed last; `/sites` and `/upwork` predate this rule.
- Commands answer only the owner, privately; jobs go to the jobs channel.
