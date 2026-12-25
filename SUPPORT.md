# Support

## What is supported

- The latest minor version of `jai_faust` is the supported line; upgrade to it.
- Patches (fix releases) are issued against the latest version only.
- Security fixes are prioritized over all other work.
- Older minors receive no backports.

## Bug or breaking change

A **bug** is behavior that contradicts the normative contract in
[SPEC.md](SPEC.md): a broken invariant, a changed exit-code meaning, a JSON
envelope that deviates from the served schema, or a fingerprint that is not
stable across re-encodes.

A **breaking change** is any change to the compatibility rules of SPEC §9:
additive-only JSON within a major version, stable exit codes 0–5 whose meaning
never changes in-major, and an additive-only manifest schema. Breaking changes
require a new major version and a SPEC revision first — they are never shipped
as patches.

## Reporting

Open a GitHub issue with:

- the output of `jai_faust --version`;
- the command you ran;
- the `--json` envelope or error code it produced (for guard or grant
  problems, include the violation code from the envelope).

## LTS

The 2.x line is the LTS line. v2.0.0 starts a 24-month support commitment
that runs from its release date (2026-12-24) to 2028-12-24. v2.1.0 is the
initial consolidation release of the 2.x LTS line: it completed the public
API and the Profiles formalization. From v2.1.0 onward, the 2.x line receives
fixes only. Within that window:

- Patches and security fixes are issued only against the latest 2.x minor
  version; earlier 2.x minors receive no backports.
- No new feature minor versions are cut during the window — the 2.x line
  receives fixes only.
- The commitment is **not** in force for 1.x: no backports to 1.x, and no
  long-term support window applies to any 1.x release.
