---
name: screen-jobs
description: Screen new job posts for scams and off-target work, and extract the rate and the client facts. Use when a job asks for screen-jobs with an input JSON file.
---

# Screen job posts

1. Read the input file. Its path is in the prompt. It is JSON:
   - `profile_md`: the owner's profile. `## My notes` is the owner's own text and the strongest rule. `## Learned` comes from the owner's past votes.
   - `posts`: new job posts. Each has `url`, `title`, `site`, `published` and `text`. `published` is empty when the date is unknown.
2. Give every post one `verdict`:
   - `scam` when the post shows a scam signal:
     - it asks for contact outside the job site (email, Telegram, WhatsApp, Discord, phone);
     - it asks for an unpaid test task, a software install, or a payment or deposit from the freelancer;
     - it is a vague template: no product, no stack detail, no deliverable ("Golang developers needed");
     - it demands talent in one country while the client is in another, or it hires many people at once for no clear project;
     - a high rate from a client with no history of paying.
   - `off-target` when the work does not fit the profile: another field, another stack, or a kind of work the notes rule out.
   - `keep` for every other post.
3. Write `reason`: one short sentence on why you gave the verdict.
4. Extract the `rate` from the text only:
   - `type`: `hourly`, `fixed` (one price for the whole job), `salary` (a yearly or monthly pay for an employee), or `unknown`.
   - `min` and `max`: the numbers of the offered range, per hour for `hourly`, per year for `salary`. Use one number for both when the post gives one. `null` when the post gives none.
   - `currency`: the ISO code, such as `USD` or `EUR`. Use `USD` when the post uses `$` and names no other currency.
5. Extract the `client` facts from the text only. Use `null` for every fact the post does not state:
   - `country`; `member_since` as `YYYY-MM-DD`; `total_spent` in the rate currency; `hire_rate` as a percent from 0 to 100; `avg_hourly_paid`; `payment_verified` as `true` or `false`.
6. Never guess a number or a fact. Never open the post URLs. Use only the input file.
7. Copy each post `url` exactly, character for character. Give one result per post.

Answer with the JSON object only:

```json
{"posts": [{"url": "...", "verdict": "keep", "reason": "...",
  "rate": {"type": "hourly", "min": 40, "max": 60, "currency": "USD"},
  "client": {"country": null, "member_since": null, "total_spent": null, "hire_rate": null, "avg_hourly_paid": null, "payment_verified": null}}]}
```
