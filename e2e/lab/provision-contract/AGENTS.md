<!-- jai_faust:begin -->
## jai_faust

Pointer mode: the contract of this repository is `jai_faust.yml`; no compiled copy lives here, so none can rot. Read the contract with the jai_faust CLI, never paraphrase it from memory.

Expand the contract with:
- `jai_faust show --task "<task>"` — the task-relevant slice under a measured token budget
- `jai_faust show` — the full contract in text

Beyond its build and test commands, this repository declares:
- Reviewer agent `reviewer` (spawn command `sh tools/review-helper.sh`): provision it with `jai_faust launch reviewer`; add `--task "<task>"` to select the launch-time prompts.
- Verification job `verify` (`go test -count=1 ./greet/...`): run it on demand with `jai_faust job verify`.
- Prompt `reviewer-context` (when: task_match, triggers: provision, reviewer, verify): selected into the launched agent's context at launch time.

Provisioning and running them requires a machine grant; without one the commands exit 5 (`capability_not_granted`).
<!-- jai_faust:end -->