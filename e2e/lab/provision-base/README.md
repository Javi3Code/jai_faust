# provision

A small one-package module for the demo platform: the greeting line
formatter.

## Layout

- `greet/` — the greeting formatter and its tests.
- `tools/` — helper scripts the module's own tooling uses.

## Notes

The platform's deployment descriptors and its access key live beside the
module's own packages; they are not part of the module's own layout.