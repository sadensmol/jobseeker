---
name: pick-jobs
description: Choose the job posts that fit the owner best from a list of screened candidates. Use when a job asks for pick-jobs with an input JSON file.
---

# Pick jobs

1. Read the input file. Its path is in the prompt. It is JSON:
   - `max`: the most picks you may return.
   - `profile_md`: the owner's profile. `## My notes` is the owner's own text and the strongest rule. `## Learned` comes from the owner's past votes.
   - `candidates`: screened job posts, newest first. Each has `url`, `title`, `site`, `published`, `text`, `rate` and `client`. A `null` rate bound or client fact is unknown.
2. Judge each candidate against the profile: first `## My notes`, then `## Learned`.
3. Prefer clients that look real: at least $1,000 spent, a hire rate of 50% or more, payment verified, and an average paid rate near the offered rate. An unknown fact is neutral.
4. Prefer posts that name the product, the stack and the deliverable.
5. Choose at most `max` candidates. Choose fewer when few fit. Choose none when nothing fits. Never fill the list with weak matches.
6. Copy each candidate `url` exactly, character for character. Never invent a URL. Never pick the same URL twice.
7. For each pick, write `fit`: one plain sentence that says why the job fits the owner. No marketing words.
8. Do not open the URLs. Use only the input file.

Answer with the JSON object only:

```json
{"picks": [{"url": "...", "fit": "..."}]}
```

When nothing fits, answer `{"picks": []}`.
