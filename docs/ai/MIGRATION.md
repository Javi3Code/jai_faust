# MIGRATION — from the bash launcher to faust

This document is the historical record. The old scripts are archived upstream in
the old dotfiles repository and are **not** part of this project; they are quoted
here so this file stands alone. Everything below is a description of code that
existed and ran, not of code that still exists.

The old tool was a set of bash functions sourced into zsh from four files plus
one JSON Schema:

| Old file | What it held | Lines |
|---|---|---|
| `my_workspaces.sh` | 10 public `ws_*` functions and 9 private `__ws_*` helpers: the workspace registry | 438 |
| `my_generic_fc.sh` | 6 personal `¡` utilities (downloads cleanup, 7z moving, dotfile linking, editor opening) | 131 |
| `my_git_utils.sh` | 6 `¡` git wrappers plus 3 helpers | 79 |
| `update_readme.sh` | `mysh_update_feats` and 2 helpers: regenerated the README feature list from comments | 46 |
| `resources/_workspace_schema.json` | JSON Schema for the registry file | 59 |

Supporting files that also disappear: `resources/json_validator.py`,
`resources/workspaces_sample.yml`, `my_workspaces_completions/` (7 zsh
completion files) and `my_generic_fc_completions/` (2 files).

---

## 1. The old data model

One file, one array, machine-global, at a hardcoded path:

```bash
# my_workspaces.sh
export MY_WORKSPACES_SRC=~/dev-tools/projects/shell_scripts/resources/workspaces.yml
```

```yaml
workspaces:
- name: --shell
  short-name: -sh
  description: Workspace for working on shell plugins, bash scripting
  path: $MY_SH_DIR
  env: code
  env-aux:
  - command: google-chrome
    resources:
    - https://chat.openai.com/
```

The schema required `name`, `short-name`, `description`, `path` and `env` on
every entry, plus an optional `env-aux` array of `{command, resources}` objects.
Two rules lived outside the schema, in Python:

```python
names = [item['name'] for item in json_data['workspaces']]
shortnames = [item['short-name'] for item in json_data['workspaces']]
if len(names) != len(set(names)):
    errors.append("\tError: Workspace.name should be unique")
if len(shortnames) != len(set(shortnames)):
    errors.append("\tError: Workspace.short-name should be unique")
```

Consequences that shape the new model:

- The registry lived outside every project, so it could not be reviewed with the
  code it described, could not be committed with the repo, and was lost if that
  one file was lost or corrupted.
- `name` had to start with `--` and `short-name` with `-`. Both were display
  conventions for fzf and zsh completion prompts, enforced by prompt loops
  (`while [[ ! $short_name =~ ^-.+ ]]`). They carry no information and force
  quoting everywhere in a shell.
- Entries were addressed by array index for updates: `workspace_index=$(__ws_get_index $short_name)`,
  then `yq eval -i 'del(.workspaces['"$(__ws_get_index $1)"'])'`. Position as
  identity is the root of the destructive bugs in section 3.

`faust` replaces this with one committed `faust.yml` per repository, one workspace
per manifest, addressed by `short` and never by index, plus a disposable index
cache that `faust scan` rebuilds (`SPEC.md` 3, 6.4).

---

## 2. The exit-code and output contract that replaces shell-convention output

The old functions printed free text and returned almost nothing:

```bash
ws_delete() {
    yq eval -i 'del(.workspaces['"$(__ws_get_index $1)"'])' $MY_WORKSPACES_SRC &&
        echo "Success!!" ||
        echo "Failed!!"
}
```

A caller could not distinguish "not found" from "write failed" from "deleted".
Success and failure both exited 0. `faust` replaces this with `--json` on every
read and the six stable exit codes (`0` ok, `1` usage, `2` invalid config,
`3` not found, `4` external tool failure, `5` capability not granted), which is
what makes the tool usable by an agent at all.

---

## 3. Function by function: `my_workspaces.sh`

### 3.1 `ws_start` — dropped, replaced by `faust scan` and `faust init`

Old shape:

```bash
ws_start() {
    echo 'workspaces: []' >$MY_WORKSPACES_SRC
}
```

It truncated the global registry to an empty list, with no validation, no backup
and no confirmation. Running it after registration destroyed every workspace
entry in one line.

Replacement: `faust scan` rebuilds the disposable index from manifests found on
disk (nothing to truncate, nothing to lose); `faust init` creates a new `faust.yml`
in a repository through the atomic temp+validate+rename path, and refuses to
overwrite a valid manifest without `--force`.

### 3.2 `ws_register` — replaced by `faust init` (non-interactive), `faust add`

Old shape:

```bash
ws_register() {
    local new_workspace='.workspaces += '$(__ws_register_interactive)
    local workspaces_backup=$MY_SH_DIR/resources/workspaces-backup.yml
    cp $MY_WORKSPACES_SRC $workspaces_backup &&
        yq eval -i $new_workspace "$workspaces_backup" &&
        __validate_workspace $workspaces_backup &&
        yq eval -i $new_workspace "$MY_WORKSPACES_SRC" &&
        echo "Success!!"
    rm $workspaces_backup
}
```

Five interactive `read` prompts built a JSON object by string concatenation
(`"name": "'"$name"'"`), so a description containing a quote or a backslash
produced invalid YAML. It required `yq`, `jq`, `python3` and `jsonspec`.

Replacement: `faust init --name ... --short ... --purpose ... --path ...`
builds the manifest with a real encoder, validates it in memory, and writes it
atomically. Adding one entry afterwards is `faust add` (a service, an MCP server,
a skill, a link), which is a no-op when the identical entry already exists.
Prompts, if anyone wants them, become an optional wrapper over those flags.

### 3.3 `ws_init` — replaced by `faust up` plus `faust show`

Old shape:

```bash
ws_init() {
    local workspace_json=$(yq eval -o=json '.workspaces[] | select(...) | {...}' "$MY_WORKSPACES_SRC" | envsubst)
    ...
        [[ -n "$ide" && "$ide" != '.' ]] && {
            $ide $directory
        }
        local args=("$2","$3")
        [[ "${args[*]}" =~ "--non-cd" ]] || cd $directory
        [[ "${args[*]}" =~ "--non-init-env-aux" ]] || ws_env_aux_init $1
}
```

Three failures in seven lines:

1. `$ide $directory` is an unquoted variable used as a command. Whatever string
   the manifest holds is word-split and executed.
2. The manifest was piped through `envsubst`, so every `$VAR` inside it was
   expanded from the caller's environment before parsing.
3. The two flags were detected by regex over the concatenation of arguments, so
   `--non-cd` matched anywhere, including inside another flag or a path.

Replacement: launching an editor is dropped entirely — it is the user's shell
alias, not a workspace contract. What remains splits cleanly: `faust up` starts
the declared services and waits for their readiness probes; `faust show <short>`
prints purpose, stack, commands, boundaries and context so a human or an agent
knows what this repo is before touching it. Both are non-interactive and both
support `--json`.

### 3.4 `ws_cd` — replaced by `faust show <short> --json` plus a shell shim

Old shape:

```bash
ws_cd() {
    local workspace_dir=$(yq eval '.workspaces[] | select(...) | .path' "$MY_WORKSPACES_SRC" | envsubst)
    cd "$workspace_dir" || echo "Failed to cd to workspace directory: $workspace_dir"
}
```

A child process cannot change its parent shell's working directory, so `faust`
does not try: it exposes the fact. `faust show <short> --json` returns `path`,
and a one-line shell function in the user's rc does the `cd`. This is a design
consequence of being a binary instead of sourced functions, and it is the one
place where the migration costs a line of shell.

### 3.5 `ws_env_aux_init` — replaced by `faust up`

Old shape:

```bash
ws_env_aux_init() {
    ...
            {$command $resources} >/dev/null 2>&1 &
            disown || echo "Error trying to open env-aux"
}
```

`$resources` was an unquoted array expansion, so every URL was word-split; output
went to `/dev/null`; processes were disowned, so there was no pid, no log, no
readiness and no way to stop them. Starting a workspace twice started everything
twice.

Replacement: `services` in `faust.yml` with an explicit readiness probe (`port`,
`http` or `log`), an explicit stop signal and timeout, supervised by
`faust up` / `faust down` / `faust status`. Each service gets a pidfile, a
command fingerprint, and a log file under the machine state directory. `up` on an
already-running matching service does nothing.

### 3.6 `ws_edit` — replaced by `faust edit`

Old shape:

```bash
ws_edit() {
    local workspace_index=$(__ws_get_index $short_name)
    local updated_workspace=$(__ws_update_interactive "$short_name")
    updated_workspace='.workspaces["'"$workspace_index"'"] = '$updated_workspace
    ...
        yq eval -i $updated_workspace "$workspaces_backup" &&
        __validate_workspace $workspaces_backup &&
        yq eval -i $updated_workspace "$MY_WORKSPACES_SRC" &&
```

This is the best part of the old design and the part that is deliberately kept:
it validated a copy before touching the original. It is also incomplete — after
the second `yq eval -i`, nothing re-reads the real file, so a partial write or a
concurrent edit is still invisible.

Replacement: `faust edit <key> --set k=v` / `--unset k`. The whole flow is
temp file, validate, `fsync`, `rename`, then re-read and compare. There is no
backup file to clean up and no second write to the original.

### 3.7 `ws_delete` — replaced by `faust rm`

Old shape:

```bash
ws_delete() {
    yq eval -i 'del(.workspaces['"$(__ws_get_index $1)"'])' $MY_WORKSPACES_SRC &&
        echo "Success!!" ||
        echo "Failed!!"
}
```

No validation before writing. And `__ws_get_index` prints `-1` for an unknown
short name, so `del(.workspaces[-1])` **deletes the last workspace in the file**
— a typo in a name silently deleted a different workspace, and yq reported
success.

Replacement: `faust rm <section>[.<name>]`, addressed by name, never by
position. Unknown name: exit 3, zero writes. Removal requires `--yes`; `--dry-run`
prints the effect; `--if-exists` gives scripts an idempotent exit code.

### 3.8 `ws_env_aux_delete` — replaced by `faust rm service.<name>` and `faust edit --unset`

Old shape:

```bash
ws_env_aux_delete() {
    local command_selector=''"$workspace_path"' ["env-aux"][] | select(.command == "'"$command"'")'
    [[ "$flag" == "--all" ]] && {
        yq eval -i 'del('"$command_selector"')' $MY_WORKSPACES_SRC
    }
    ...
        yq eval -i 'del('"$command_selector"'.resources['"$resource"'])' $MY_WORKSPACES_SRC
```

Writes were applied directly to the live registry with no validation, and the
resource index came from an `awk` transformation of fzf output plus
`cat -n | awk '{$1=$1-1; print}'`, so an off-by-one deleted the wrong resource.
The two flags (`--all`, `--show`) were two different code paths over the same
selectors.

Replacement: `faust rm service.<name>` removes a whole service;
`faust edit --unset` removes a single field or list entry by name. No interactive
selection, so no index arithmetic to get wrong.

### 3.9 `ws_env_aux_edit` — replaced by `faust add service`, `faust edit --set`

Old shape:

```bash
            [[ "$flag" == "--clip" ]] && {
                local resource=$(xpaste)
                ...
                    yq eval -i '.workspaces['"$workspace_index"'].["env-aux"]['"$env_aux_index"'].resources += ["'"$resource"'"]'
```

Clipboard ingestion (`xpaste`), a `read -p` confirmation, and a YAML value built
by string interpolation into a yq expression — a URL containing a quote breaks
the whole file. `--from-all-ws` piped every other workspace's URLs into fzf and
appended the selection.

Replacement: `faust add` appends a structured entry, idempotently, and
`faust edit --set` changes a field. Clipboard access is dropped from the core:
it needs `xclip`/`xpaste` and is unavailable to an agent.

### 3.10 `ws_show` — replaced by `faust ls` and `faust show`

Old shape:

```bash
    --all) yq -C -P eval '.' $MY_WORKSPACES_SRC | envsubst ;;
    --keys) yq -C -P eval '.workspaces[] | { "name": .name, short-name: .short-name, ... }' $MY_WORKSPACES_SRC ;;
    --key=*) yq eval '.workspaces[] | select(...)' $MY_WORKSPACES_SRC | envsubst ;;
```

Output was colored yq text piped through `envsubst`, so an agent had to parse
human formatting and inherited environment expansion. There was no JSON mode at
all, which is the single biggest reason the tool could not be used by an agent.

Replacement: `faust ls` (inventory; `--short` for handles, `--stale` for index
drift), `faust show [short]` (one workspace; `--section`, `--field`). Both accept
`--json` and emit one document with the `faust/v1` envelope.

---

## 4. Private helpers of `my_workspaces.sh`

| Old helper | Fate | Reason |
|---|---|---|
| `__validate_workspace` | kept as `faust validate` | It piped YAML to JSON and ran a Python schema validator. Kept as a first-class command with the same sequencing idea (validate before write), reimplemented natively with stable error codes. |
| `__ws_get_index` | dropped | Returned a positional index, and echoed both `-1` and the index when not found. `faust` addresses by `short`. |
| `__ws_register_interactive` | dropped from core | Five `read` prompts and JSON built by string concatenation. Flags replace it. |
| `__ws_update_interactive` | dropped from core | Same, plus it depended on an unset global `$workspace_index` and on a misspelled `$shortname`. |
| `__ws_add_env_aux_interactive` | dropped from core | Prompt loop; `IFS=',' read -rA resource_array` is zsh-only syntax, so the file was not even portable bash. |
| `__ws_parse_new_val` | dropped | "Empty input keeps the old value" — a prompt concern, meaningless with flags. |
| `__ws_fzf_prompt` | dropped | Interactive fuzzy selection with emoji markers; unusable by an agent and a hard dependency on `fzf`. |
| `__ws_get_short_names` | dropped | Built zsh completion strings by quoting with `"` inside yq expressions. `faust ls --short --json` is the replacement. |
| `__ws_get_commands_by_short_name` | dropped | Same, for completion of `--env-aux-command`. |

---

## 5. Discarded personal utilities

None of these are reimplemented. They were personal conveniences in a shell
profile, not part of a workspace contract. Three of them can destroy files or
configuration, which is why they are dropped rather than ported.

| Old function | What it did | Fate and reason |
|---|---|---|
| `¡nav` | `¡nav() { }` — empty body. | Dropped. Never implemented. |
| `¡cleandw` | `find $MY_DOWNLOADS_DIR -mindepth 1 -maxdepth 1 -exec rm -r {} +` | Dropped. Unbounded destructive delete of the user's Downloads directory. |
| `¡batch_zZmv` | `for zip_file in "$MY_DOWNLOADS_DIR"/*.zip; do ¡zZmv -f "$(basename "$zip_file")" -t rep -o dw; done` | Dropped. Part of the downloads workflow, not a workspace concern. |
| `¡zZmv` | `zipPathAbs=$src/$zipSrc; 7z x "$zipPathAbs" -o"$src" && mv "$src/${zipSrc%.*}" "$target" && rm "$zipPathAbs"` | Dropped. Requires `7z`, extracts then moves then deletes; a file manager task. |
| `¡symlnk` | `ln -s "$file" -t "$EXT_SCRIPTS_DIR"` over every `*.sh` and `*_completions` file | Dropped. Dotfile installation belongs to the dotfiles manager. It also computed a `$target_dir` it never used. |
| `¡shupdt` | `find $MY_SH_DIR -type f -name "*.sh" -exec cp {} $EXT_SCRIPTS_DIR/ \;` | Dropped. Copied shell scripts into a zsh directory; `faust` ships one binary. |
| `¡open` | `"$command" "${files[@]}"` with `--zshrc`, `--generics`, `--gits`, `--with=` | Dropped. Editor launching is a shell alias. It also called `shift` inside a `for arg in $@` loop, which has no effect. |
| `__zZmv_args_parser` | Mapped `rep`/`dw` to two hardcoded home paths. | Dropped with `¡zZmv`. |
| `¡emptycommit` | `git commit --allow-empty -m "$*"` | Dropped. One-line git wrapper. |
| `¡setupstream_branch` | `¡setupstream_push` then `git branch --set-upstream-to=origin/$branch $branch` | Dropped. One-line git wrapper; also depended on `__actual_branch` parsing `git branch` output with `sed`. |
| `¡setupstream_push` | `git push -u origin $branch` | Dropped. One-line git wrapper. |
| `¡delbranch` | `getopts "b:o:"` with `-o r` (remote), `-o l` (local), `-o lr`; ran `git push origin "$1" -d` and/or `git branch "$1" -D` | Dropped. Destructive branch deletion, and the loop re-ran the deletion for each parsed flag. |
| `¡backupbranch` | `git checkout -b "$(__actual_branch)-backup"` or `git branch ...` | Dropped. One-line git wrapper. |
| `¡orphanbranch` | `git checkout --orphan $1` with optional `git rm -r --cached` | Dropped. Destructive git operation with no confirmation. |
| `__actual_branch`, `__del_rm_branch`, `__del_loc_branch` | Helpers for the above. | Dropped with their callers. |
| `mysh_update_feats` | Rewrote the README feature section with `sed`, extracting `# *pb*name: description**` marker comments from every `*.sh` and writing emoji-prefixed bullets | Dropped. Generated documentation rotted silently: it ran two background subshells (one cleaning, one writing) with `disown`, so the order of clean and write was undefined. `faust` documents itself by hand in `SPEC.md` and by contract in the skill. |
| `__clean_additional_info`, `__write_additional_info` | `sed -i '/\$\$ Features \$\$/,/------/{//!d}'` and `sed -i '/\$\$ Features \$\$/a\...'` | Dropped with `mysh_update_feats`. |

---

## 6. What the old design got right and is kept

1. **Validate before write.** `ws_register` and `ws_edit` wrote to a backup copy
   first, validated it, and only then applied the change to the real file. The
   intent is correct and is kept, strengthened: `faust` validates the candidate
   bytes, then atomically renames them into place, then re-reads the result. The
   improvement is that the original is never a write target at all.
2. **Schema separated from invariants.** `_workspace_schema.json` described the
   shape, and `json_validator.py` enforced the two rules a schema cannot express
   (unique `name`, unique `short-name`). `faust` keeps exactly that split: struct
   tags and a strict decoder for shape, `faust validate` for the 18 invariants in
   `SPEC.md` 3.5, each with a stable error code.
3. **Personal configuration outside the repository.** The registry lived in the
   user's own `dev-tools` tree, not in any project, so no project could inject
   entries. `faust` inverts the file and keeps the principle: the manifest lives
   in the repo because it describes that repo, while everything machine-owned —
   grants, index, logs, pids, resolved grants — lives under `~/.config/faust` and
   `~/.local/state/faust`. Machine-owned files are never committed and never
   writable from a manifest.
4. **Documentation generated from code.** The intent — one place that lists what
   the tool can do, updated from the source of truth — is kept. The mechanism is
   not: instead of `sed` rewriting a README from comment markers, the contract
   lives in `SPEC.md` and the operating rules in `skills/faust/SKILL.md`, both
   written by hand and both checked in.
5. **Short handles.** `short-name` existed so nobody types a long name. Kept as
   `short`, now documented as a stable primary key rather than a display string,
   with an explicit rule for what happens when it changes.
6. **A single entry point per intent.** Two flags on `ws_init` (`--non-cd`,
   `--non-init-env-aux`) let one command skip parts of itself. Kept as a
   principle: `faust` keeps one command per intent instead — `up` starts
   services, `show` reports, `edit` changes — so no command needs a negation flag.

## 7. What is deliberately abandoned

- **A single global registry as the source of truth.** It could not be reviewed
  with the code, and losing it lost everything. Replaced by one committed
  manifest per repo plus a disposable cache.
- **Array index as identity.** `del(.workspaces[-1])` on a missing name is the
  canonical example. Every object is addressed by name.
- **Writing the live file and validating a copy.** The order is inverted:
  validate the candidate, then rename.
- **`envsubst` over data.** Whole-file expansion of the caller's environment is
  replaced by `${VAR}` from a machine whitelist.
- **Interactive prompts as the primary interface.** Five `read` prompts, a
  confirmation prompt, and two `fzf` selectors are all replaced by flags. An
  agent cannot answer a prompt, so a prompt-based core is unusable by half the
  intended users.
- **Unquoted variables used as commands.** `$ide $directory` is not an interface.
- **`disown`ed background children with output to `/dev/null`.** No pid, no log,
  no readiness, no stop. Replaced by pidfiles, logs, probes and signals.
- **A zsh-only implementation.** `IFS=',' read -rA` and zsh completion functions
  bound the tool to one shell, on Linux, with `yq`, `jq`, `python3`, `fzf`,
  `p7zip` and `xclip` installed. Replaced by one static binary with no runtime
  dependency.
- **Comments as documentation.** The `# *pb*name: description**` markers existed
  only to be scraped into a README. Dropped with the scraper.
- **Personal file utilities inside the tool.** Downloads cleanup, 7z moving,
  dotfile symlinking, editor launching and six git wrappers are archived, not
  ported.

---

## 8. What a migrating user will notice

| Before | After |
|---|---|
| `ws_start` wipes the registry | `faust scan` rebuilds a cache; nothing is wiped |
| `ws_register` (5 prompts) | `faust init --name --short --purpose --path` |
| `ws_init <short>` opens the IDE, `cd`s, starts browsers | `faust up` (services) + `faust show <short>` (context); `cd` is a shell alias |
| `ws_cd <short>` | `faust show <short> --json` and a one-line `cd` shim |
| `ws_show --all` / `--keys` / `--key=x` | `faust ls` / `faust ls --short` / `faust show x`; add `--json` for machines |
| `ws_edit <short>` (prompts) | `faust edit <key> --set k=v` |
| `ws_delete <short>` (may delete the last entry) | `faust rm <section>[.<name>] --yes` |
| `ws_env_aux_init` (disowned children) | `faust up` with readiness, then `faust status`, then `faust down` |
| `workspaces.yml` at a fixed home path | `faust.yml` committed in each repo; `faust.lock` for capabilities; grants in `~/.config/faust/grants.yml` |
| Silent success on failure | Six stable exit codes and a JSON envelope on every read |
| Trust: a cloned dotfile could add anything | `faust suite plan`, then `faust grant --allow <cap>` per capability; a cloned repo can never enable itself |

## 9. Migrating one real workspace

1. `cd <repo>` and run `faust validate` to see what is missing.
2. `faust init --name <slug> --short <handle> --purpose '<one paragraph>'`.
3. `faust add service <name>` for each old `env-aux` entry that is still a
   long-running service; drop the browser-launcher entries.
4. `faust edit commands --set test.cmd='<old command>'` and likewise for
   `build`, `lint`, `run`.
5. `faust edit boundaries --set deny_paths=<glob>` for anything an agent must not
   touch, and `deny_commands` for anything it must not run.
6. `faust add tooling.mcp ...`, `faust add tooling.skills ...` for capabilities.
7. `faust validate --strict`, then `faust suite plan` to see what the repo now
   requests, then `faust grant --allow <cap>` for each one you accept.
8. `faust suite lock`, then `faust suite apply --yes` to record the local
   resolution. Later, `faust suite check` in CI fails on drift, not on a missing
   grant. Commit `faust.yml` plus `faust.lock`. Never commit
   `~/.config/faust/grants.yml`; it is not in the repo and must not be.
