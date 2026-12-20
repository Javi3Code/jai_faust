# Research note — external agent-harness signals, 2026-12-19

Hand-written research note from the weekly online research sweep (window 2026-12-12..2026-12-19).
It registers two external signals as evidence only; it adds no requirement, no code change and no
contract change. The parent research case is kept in a private workspace outside this
repository and is not published; this note is self-contained evidence.

Sources:

1. Vercel `HarnessAgent` v2, 2026-12-16 — https://vercel.com/changelog/harnessagent-v2-durable-execution
2. OpenAI Agents SDK Python v0.28.0, 2026-12-18 — https://github.com/openai/openai-agents-python/releases/tag/v0.28.0

Labels follow the convention of `docs/ai/AGENT-ENV.md:3-4` (a historical local
reference, not part of the published tree): **documented** (the source says so —
source and date cited), **verified** (read in this tree or run here — `path:line`),
**historical** (read at the time of the note against `docs/ai/AGENT-ENV.md` or
`docs/ai/VOCABULARY-MAP.md`, local references that are NOT part of the published
tree — not verified against published evidence), **inferred** (reasoning over
labelled facts, never a measurement).

## Why this matters for jai_faust

jai_faust's core sentence is "the repo requests, the machine grants": the manifest asks, the owner
disposes, and activation stays an owner act — `grant --propose` never grants,
`grant --allow --from-proposal` is the owner's act and stamps `expires_at`, expiry is a static
check at consumption time, drift fails closed with exit 2 (`config_invalid`:
`lock_drift` / `grant_drift`, §5.3), and ungranted activation exits 5
`capability_not_granted` (**verified** `docs/ai/SPEC.md:572-609`, sections 5.3–5.4).

Both external signals build approval surfaces in the same problem space, and the overlap is
precise:

- Path and command-prefix boundaries: HarnessAgent v2 ships `builtinToolApprovalPolicy` with path
  and command-prefix rules (**documented** Vercel changelog, 2026-12-16); jai_faust declares
  `tools.allowed` / `tools.denied` and `boundaries` as declarative lists that are read, never
  executed (**historical** `docs/ai/VOCABULARY-MAP.md`, table row "Common Agent Specification v0.44.1 §12" — local reference, not published).
- Tool allow/deny and per-tool approval: OpenAI Agents SDK v0.28.0 adds
  `mcp_config={"tool_needs_approval": True}` for per-agent approval of local MCP tool calls
  (**documented** release notes, 2026-12-18); jai_faust's `tooling.permissions` and `tools` cover the
  same noun as declaration only (**historical** `docs/ai/AGENT-ENV.md:31-38` — local reference, not published).
- Workspace trust gating: HarnessAgent v2's `sandboxConfig.trustPolicy` gates workspace
  instruction files, skills and harness settings (**documented** Vercel changelog, 2026-12-16);
  jai_faust gates activation of skills and instructions behind per-capability grants and exits 5
  `capability_not_granted` without them (**historical** `docs/ai/VOCABULARY-MAP.md`, "Qué no adopta
  jai_faust" — local reference, not published).
- Sandbox hardening: the OpenAI release notes list setuid/setgid clearing, read-only mounts and
  named-pipe rejection (**documented** release notes, 2026-12-18); jai_faust has no runtime sandbox —
  it declares, fingerprints and issues deterministic verdicts, and the harness loads
  (**historical** `docs/ai/VOCABULARY-MAP.md`, "El comportamiento de loader" — local reference, not published).

The closest-looking mechanism in the cited sources is the OpenAI SDK's session renewal, and it is
not the same thing: `renew_expired_session=True` renews an expired server-issued MCP session on a
later request without replaying the failed call (**verified**
https://github.com/openai/openai-agents-python/releases/tag/v0.28.0, full release notes opened by
the parent) — that is SESSION renewal, not an owner-signed grant with expiry. jai_faust's `expires_at`
is a static check at consumption time with no auto-renewal, and drift fails closed with exit 2
(**verified** `docs/ai/SPEC.md:572-609`, §5.3–5.4); the SDK mechanisms are runtime approval/replay and
session renewal, a different trust shape (**inferred** over the two labelled facts above).

What is absent from both cited sources: no evidence found in either the Vercel changelog or the
OpenAI release notes of owner-signed machine grants, grant provenance (`granted_by`), grant
expiry (`expires_at`), or fingerprint-drift fail-closed behaviour. This is recorded as absence of
evidence in the cited sources, not as proof the features do not exist elsewhere.

## External dialects

### Vercel HarnessAgent v2 (2026-12-16)

- Durable execution through a `World` backend: runs recover from crashes and sessions continue
  across processes (**documented** https://vercel.com/changelog/harnessagent-v2-durable-execution,
  2026-12-16; changelog opened directly by the parent, **verified** as read).
- Adapters for Claude Code, Codex, fx, OpenCode and Pi (**documented**, same source).
- `builtinToolApprovalPolicy` with path and command-prefix rules (**documented**, same source).
- `sandboxConfig.trustPolicy` gating workspace instruction files, skills and harness settings
  (**documented**, same source).
- MCP servers configured via `mcpServers`; multitenant session isolation (**documented**, same
  source).
- v1 harness sessions are not compatible with v2 adapters (**documented**, same source).

### OpenAI Agents SDK Python v0.28.0 (2026-12-18)

- `mcp_config={"tool_needs_approval": True}` — per-agent approval for local MCP tool calls
  (**documented** https://github.com/openai/openai-agents-python/releases/tag/v0.28.0,
  2026-12-18; release notes opened by an explorer, **verified** as read).
- Optional typed A2A client (**documented**, same source).
- Sandbox hardening fixes: setuid/setgid clearing, read-only mounts, named-pipe rejection
  (**documented**, same source).
- `mcp_config={"tool_needs_approval": True}` adds per-call approval alongside server rules; on
  `MCPServerStreamableHttp`, the opt-in `renew_expired_session=True` renews an expired
  server-issued session on a later request without replaying the failed call — this is SESSION
  renewal, not an owner-signed grant with expiry (**verified**
  https://github.com/openai/openai-agents-python/releases/tag/v0.28.0, full release notes opened
  by the parent).
- Bug fixes: recheck shell and patch tools when resuming a run; apply agent approval rules to
  prefetched tools; keep hosted tool configuration out of saved approvals; require a unique tool
  definition during session recovery; keep host credentials out of explicit tool environments;
  redact hosted MCP credentials in debug logs (**verified**, same source).
- Release-readiness: the new local MCP policy uses saved-state schema 1.27 — older workers cannot
  read opt-in MCP approval state; upgrade all workers before enabling the policy, and after a
  restore, restore the same servers/accounts/policies and approve pending calls again
  (**verified**, same source).

## No verdict

This note registers evidence only. There is no adoption decision, no code change and no contract
change; neither SDK was run or installed, and nothing here is a measurement.

## Open questions

1. Does either SDK support owner-signed grants with expiry and fail-closed fingerprint drift?
   No evidence found in the cited sources today. Cheap next check: read each project's
   authorization/grant documentation pages and record a card in the parent research case. Owner:
   repo owner.
2. Should `docs/ai/VOCABULARY-MAP.md` (historical local reference, not published) gain these two
   signals as external dialect rows? Cheap next
   check: draft the candidate rows against the existing table shape and review before adding.
   Owner: repo owner.
3. Does the Pi adapter in HarnessAgent v2 change anything for our own harness? No evidence either
   way today. Cheap next check: inspect the adapter's public interface against our Pi extension
   surface. Owner: repo owner.