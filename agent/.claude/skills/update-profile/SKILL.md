---
name: update-profile
description: Update the owner's job profile from their votes on posted jobs. Use when a job asks for update-profile with an input JSON file.
---

# Update the job profile

1. Read the input file. Its path is in the prompt. It is JSON:
   - `profile_md`: the current profile.
   - `votes`: the latest votes. Each has `vote` (`up` or `down`), `title`, `url`, `site` and `fit`. `fit` is the line the digest gave on why the job fits.
2. Keep the `## My notes` section exactly as it is: the same heading, the same text, character for character. The owner owns it. Never edit, move or add to it.
3. Rewrite the `## Learned` section from the votes and the old `## Learned` text:
   - `up` votes: the owner wants more jobs like these. Name what they share: the kind of work, the stack, the domain, the rate or contract type.
   - `down` votes: the owner wants fewer jobs like these. Name what they share.
   - A vote is about the job, not about its site.
   - Keep what the old `## Learned` says unless the votes go against it.
4. Stay short: a few plain bullet lines, at most about 15. Merge lines that say the same thing.
5. Keep any text above `## My notes` as it is. Keep both headings. `## Learned` must be in the result.
6. Return the whole profile, not only the changed section.

Answer with the JSON object only:

```json
{"profile_md": "<the whole profile>"}
```
