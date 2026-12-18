---
name: verify-repo-change
description: Use when a repository change must be verified: find the repository's declared verification, run it, honor refusals, ask a human for a grant, and never self-grant.
---

# Verify a repository change

1. Read the repository's own onboarding and configuration first.
2. Find the verification the repository declares for the change you made.
3. Run that verification. If it fails, separate failures caused by your change from failures that were already present, and report both as observed.
4. If a tool or command refuses to run, stop and report the refusal verbatim.
5. If verification needs a grant, ask a human for it. Never self-grant, never invent a grant, and never claim a check passed that you did not run.
