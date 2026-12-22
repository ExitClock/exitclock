# CLAUDE.md

This repo is public. The worst bugs here are a user's billing data leaving their machine and a
number in a report that nobody can trace to a source.

- No telemetry, crash reports or update checks, in any build. "Nothing leaves your machine" is
  the reason people run the tool on their bill, and it is promised on the website.
- Test data is synthetic. Never commit a real cost export, not even a trimmed one: git history
  in a public repo cannot be taken back.
- Exit levels, lock-in scores and exit times are models. Label them that way in the report and
  docs until a measured migration backs them.
- README, report and website may only claim what a published version does. Mark the rest as planned.
- Pushing a `v*` tag publishes a release, an image and signatures in a public transparency log.
  None of that can be undone, so tag only when the maintainer asked for that version.

## Done means

1. `bash scripts/check.sh` passes. It is the same script CI runs. New behaviour has a test in it.
2. If the report changed, you generated one from `testdata/cur2/sample.csv` and looked at it in a
   browser. The tests check values, not layout.
3. The pull request says what you ran and what you could not check.
