---
layout: docs
title: Usage skill commands
nav_title: Usage skills
command: skills
order: 2
subcommands:
  - install
  - update
  - remove
  - list
  - show
  - roles render
---

`agentbox skills` installs AgentBox's own usage skills for host agents and
keeps them current. The skills are embedded in the binary, carry the running
version in their front matter, and are version-matched so an agent can tell
whether its instructions are stale. No network access, registry, or package
manager is involved.

This command is separate from [`agentbox skill`]({{ '/cli-reference/skill/' | relative_url }}),
which selects host skills and plugin bundles to deliver **into** an agent's
sandbox. `agentbox skills` documents how to drive AgentBox itself.

Three usage skills are shipped:

| Skill | Covers |
| --- | --- |
| `agentbox-cli` | Starting, inspecting, attaching to, syncing, and deleting runs; project, profile, and policy basics; the blocked-host recovery path. |
| `agentbox-api` | The local HTTP API and the Fleet and Setup surfaces in the GUI. |
| `agentbox-orchestrator` | A planned issue-to-PR workflow with separate workers, verification, independent review, and gated merge. |

The installation adds eight roles for coding assistants: one orchestrator role
that coordinates the issue-to-PR workflow, plus seven worker roles for
individual steps such as triage, planning, implementation, and review. AgentBox
writes each role in the format used by Claude Code, Codex, and OpenCode. Use
orchestration when a task benefits from a planned workflow with independent
checks; individual AgentBox runs do not require it. See the detailed stage
contract in
[the bundled orchestrator skill](https://github.com/dmartinol/agentbox/blob/main/internal/skills/agentbox-orchestrator/SKILL.md).

Install the skills on the host where your coding assistant runs, then restart
the assistant session:

```sh
agentbox skills install
agentbox skills list
```

Example prompts:

```text
Use agentbox-orchestrator to configure orchestration for this project. Use AgentBox for every shell-executing development worker. Ask me to choose the available agent profiles and models. Show the effective selections and save them at project scope. Do not start an issue workflow.

Take issue 42 to a merged pull request with the orchestrator flow. Use the existing configuration.
```

More reusable prompts are collected in [Example prompts]({{ '/prompts/' | relative_url }}).

## install
{: #skills-install }

Install the embedded skills and create the links for the selected harnesses.

```text
agentbox skills install [--agent a,b|--target T] [--all] [--local] [--dir PATH] [--skip-roles] [--force] [--dry-run] [--json]
```

| Flag | Default | Description |
| --- | --- | --- |
| `--agent` | detected | Comma-separated harnesses to install for: `claude`, `codex`, `opencode`. Claude and OpenCode receive a link; Codex is reporting-only. |
| `--target` | — | Deprecated alias for `--agent`. `agents` writes only the canonical copies; `codex`, `claude`, `opencode` select one harness; `all` selects all three. |
| `--all` | `false` | Install for every harness regardless of directory detection. |
| `--local` | `false` | Put the canonical root at `./.agents/skills` for the current project and link into `./.claude/skills` and `./.opencode/skills`. |
| `--dir` | — | Escape hatch: write plain copies of every shipped skill file under this directory with no links, manifest, or lifecycle. Refused inside `~/.codex/skills`. With `--force`, a replaced file is first moved to `<dir>/.agentbox-skill-backups/<timestamp>/`; an unreadable path is refused and left in place. |
| `--force` | `false` | Replace modified copies, unreadable managed files, and foreign destinations, backing up the previous content first. |
| `--skip-roles` | `false` | Install only the usage skills; leave the harness agent roles untouched. |
| `--dry-run` | `false` | Report the planned changes without touching the filesystem. |
| `--json` | `false` | Print the result list as JSON. |

A harness counts as detected when its parent directory exists (`~/.claude`,
`~/.config/opencode`, `~/.codex`). Detected defaults never create a harness
directory; an explicit `--agent` or `--all` does. The canonical
`~/.agents/skills` root is always created by `install`.

`install` is idempotent: unchanged copies and correct links are reported as
`unchanged`, one result per file. Stale files that still match the manifest
are refreshed in place. A modified file — anything that differs from what the
manifest recorded and from the embedded skill — is preserved and refused
unless `--force` replaces it after a backup. The backup rule also covers
`--dir` installs, where the previous file lands under
`<dir>/.agentbox-skill-backups/<timestamp>/`. The same rule protects foreign
destinations: an existing real directory or foreign symlink at a link path is
reported and skipped unless `--force`. In the managed layout, a path that
exists but cannot be read is reported as `unreadable`; `--force` moves it into
the backup and writes the shipped file. The same applies when a regular file or
symlink occupies the canonical skill directory itself: without `--force` it is
refused, and with `--force` it is backed up and the directory is recreated. A
`--dir` install refuses an unreadable path without touching it.

The same invocation writes the eight agent roles for every selected harness in
its native format. `--local` and `--dir` report every role as skipped because
agent roles are global-only.

On the first `install` or `update`, AgentBox also migrates copies that older
releases wrote into `~/.codex/skills/agentbox-*`: directories containing
nothing but a byte-identical `SKILL.md` are removed; anything else is
reported and left alone unless `--force` removes it after a backup.

**Examples**

```sh
agentbox skills install
agentbox skills install --agent claude,opencode
agentbox skills install --target codex        # deprecated; canonical copy + Codex reporting
agentbox skills install --local
agentbox skills install --dir ./project/.skills
agentbox skills install --skip-roles
agentbox skills install --force
```

## update
{: #skills-update }

Refresh the managed copies after upgrading AgentBox, and recreate their
links.

```text
agentbox skills update [--agent a,b] [--all] [--local] [--skip-roles] [--force] [--dry-run] [--json]
```

| Flag | Default | Description |
| --- | --- | --- |
| `--agent` | detected | Comma-separated harnesses to relink for. |
| `--all` | `false` | Relink for every harness regardless of detection. |
| `--local` | `false` | Update the project-scoped `./.agents/skills` root. |
| `--skip-roles` | `false` | Update only the usage skills; leave the harness agent roles untouched. |
| `--force` | `false` | Replace modified copies after a backup. |
| `--dry-run` | `false` | Report the planned changes without touching the filesystem. |
| `--json` | `false` | Print the result list as JSON. |

`update` refreshes files that are `current` or `stale` and skips a skill whose
`SKILL.md` is `missing` or whose canonical skill path is a regular file or
symlink instead of a directory (run `install --force` for those). For an
installed skill, `update` also adds files this binary ships but the install
predates, so a version 1 install gains the orchestrator templates. Modified
files are skipped unless `--force` replaces them after a backup; unreadable
files inside a real skill directory are repaired the same way. A blocker at the
canonical skill path itself cannot be repaired by `update --force`: it moves
the blocker into the backup and then skips the skill because `SKILL.md` is
gone, so use `agentbox skills install --force`. With `--force`, a symlink at
the canonical skill path is moved into the backup as the link entry itself;
its target is never changed. Dangling harness links are repaired without
`--force`, and the legacy `~/.codex/skills` migration runs on `update` as
well. Stale roles are rendered again at the new binary version; a role file
that was never installed is reported instead of created.

## remove
{: #skills-remove }

Delete the copies and links recorded in the manifest.

```text
agentbox skills remove [--agent a,b] [--all] [--local] [--skip-roles] [--force] [--dry-run] [--json]
```

| Flag | Default | Description |
| --- | --- | --- |
| `--agent` | — | Remove only the links of these harnesses; the canonical copies and the other links stay. |
| `--all` | `false` | Remove every recorded copy and link (same as the default). |
| `--local` | `false` | Remove from the project-scoped `./.agents/skills` root. |
| `--skip-roles` | `false` | Remove only the usage skills; leave the harness agent roles untouched. |
| `--force` | `false` | Remove modified copies after a backup. |
| `--dry-run` | `false` | Report the planned removals without touching the filesystem. |
| `--json` | `false` | Print the result list as JSON. |

`remove` deletes only manifest-recorded paths, including every managed
template. A recorded template is removed only when it matches the hash in the
recorded manifest; a recorded `SKILL.md` is also removed when it matches the
rendered copy embedded in the running binary. A recorded file that matches
neither is refused unless `--force` removes it after a backup; the manifest
record is kept while such a file remains. Foreign files and directories
sitting at recorded link paths, and files at shipped template paths that
AgentBox never recorded, are always left alone, even when such a template file
is byte-identical to the shipped template. When the manifest runs empty, the
manifest file itself is removed. `remove --agent codex` is a no-op for skills by design:
Codex reads the canonical copy directly, so there is no Codex link to remove.
For roles, `--agent` selects the harness renderings to delete. A role file that
no longer matches its recorded hash is refused unless `--force` backs it up
and removes it.

## list
{: #skills-list }

Show the embedded version of each skill and role and the state of every copy
on disk.

```text
agentbox skills list [--local] [--json]
```

| Flag | Default | Description |
| --- | --- | --- |
| `--local` | `false` | Read the project-scoped `./.agents/skills` root. |
| `--json` | `false` | Print the status as JSON. |

States are derived from the `sha256` of the installed file, not its version
line, so a hand-edited copy that keeps the version line still reports as
`modified`:

| Row | State | Meaning |
| --- | --- | --- |
| `agents` | `current` | Byte-identical to the embedded skill of this binary. |
| `agents` | `stale` | Byte-identical to the manifest record, but the binary is newer. |
| `agents` | `modified` | Differs from both the manifest and the embedded skill. |
| `agents` | `invalid` | Front matter does not parse as strict YAML. |
| `agents` | `missing` | No canonical copy. |
| `agents` | `unreadable` | The path exists but cannot be read, for example because of permissions, because it is not a file, or because the skill directory entry is a symlink, dangling or pointing elsewhere. Repair it with `agentbox skills install --force`; the link or blocker entry itself is backed up and a symlink target is left untouched. |
| `claude`, `opencode` | `current` | Link points at the canonical copy and a skill file is reachable through it. |
| `claude`, `opencode` | `broken-link` | Symlink resolves nowhere or has no skill behind it. |
| `claude`, `opencode` | `foreign` | A real directory, file, or foreign symlink occupies the link path. |
| `claude`, `opencode` | `missing` | No link. |
| `claude`, `opencode` | `unreadable` | The link path exists but cannot be inspected. |
| `codex` | `legacy` | Leftover copy in `~/.codex/skills` from an older release. |
| `codex` | `missing` | No leftover copy (the normal state; Codex reads the canonical root). |

Skills that ship templates also report one `file` row per template, derived
from the same hashes:

| Row | State | Meaning |
| --- | --- | --- |
| `file` | `current` | Byte-identical to the shipped template of this binary. |
| `file` | `stale` | Byte-identical to the manifest record, but the binary is newer. |
| `file` | `modified` | Differs from both the manifest and the shipped template. |
| `file` | `missing` | No installed template at that path. |
| `file` | `unreadable` | The template path exists but cannot be read; `--force` replaces it after a backup. |

The `agents` row still describes `SKILL.md`, so existing `SKILL.md` and link
rows keep their meaning.

Roles follow every skill in the same output. The role header is marked
`(role)` in text output, and each role reports one row per harness. The skill
and controller role share the name `agentbox-orchestrator`; the text marker and
the JSON `kind` field distinguish them.

| Row | State | Meaning |
| --- | --- | --- |
| `claude`, `codex`, `opencode` | `current` | Byte-identical to the embedded role rendered for this binary. |
| `claude`, `codex`, `opencode` | `stale` | Byte-identical to the manifest record, but the binary is newer. |
| `claude`, `codex`, `opencode` | `modified` | Differs from both the manifest and the embedded role. |
| `claude`, `codex`, `opencode` | `missing` | No agent file at the role path. |
| `claude`, `codex`, `opencode` | `unreadable` | The path exists but cannot be read. |

`list` only reads, so it works when the home directory is read-only or
unavailable.

## show
{: #skills-show }

Print one embedded skill to standard output with the version substituted.

```text
agentbox skills show NAME [--json] [--role]
```

`--json` prints `{name, version, description, content}` instead of the raw
markdown. Valid skill names are `agentbox-cli`, `agentbox-api`, and
`agentbox-orchestrator`. `show` also accepts a role name (`agentbox-orchestrator`,
`agentbox-triage`, `agentbox-planner`, `agentbox-implementer`,
`agentbox-fixer`, `agentbox-verifier`, `agentbox-reviewer`, or
`agentbox-retro`) and prints its canonical YAML definition; `--json` then
prints `{name, kind: "role", description, content}`. The skill and controller
role share the name `agentbox-orchestrator`, so that name prints the skill by
default; pass `--role` to print the controller definition instead. `show`
performs no writes and does not need a home directory.

**Example**

```sh
agentbox skills show agentbox-cli
agentbox skills show --json agentbox-api
agentbox skills show agentbox-reviewer
agentbox skills show --role agentbox-orchestrator
```

## roles render
{: #skills-roles-render }

Render one role in a harness's native format without touching the installed
files.

```text
agentbox skills roles render <role> --harness claude|codex|opencode [--model MODEL] [--effort EFFORT]
```

`--model` and `--effort` override the role's optional per-harness selection
for this rendering only. A role with no model selection renders no model field
and inherits the harness default. The output goes to standard output, so a
project can keep a per-issue copy without editing the global agent file:

```sh
agentbox skills roles render agentbox-reviewer --harness codex \
  --model MODEL --effort high > /tmp/issue-reviewer.toml
```

## JSON output
{: #skills-json }

`install`, `update`, and `remove` print a stable array of actions:

```json
[
  {
    "skill": "agentbox-cli",
    "target": "claude",
    "path": "/home/user/.claude/skills/agentbox-cli",
    "action": "linked",
    "detail": ""
  }
]
```

`target` is `agents` (canonical copy), a harness name (`claude`, `opencode`,
`codex`) for a role or link, `roles` for a role row skipped because the scope
is global-only, or `dir` for `--dir` installs. `file` names the acted-on file
relative to the skill directory, such as `SKILL.md` or `issue.md`; it is
omitted on link results. `action` is one of `installed`, `updated`,
`unchanged`, `linked`, `migrated`, `removed`, or `skipped`, with `would-`
prefixed counterparts in dry runs. `list` prints the status tree described
above, including a `files` array of template states for skills that ship
templates and role entries marked `kind: "role"`, and `show` prints the
single-skill or single-role object.

`agentbox doctor` reports the same states for skills and roles: stale copies,
modified copies, invalid front matter, unreadable canonical paths, missing and
unreadable template or agent files, broken links, and legacy Codex copies each
come with the exact command that fixes them. An unreadable canonical path is a path that exists but
cannot be read as a skill directory, such as a regular file, a dangling
symlink, or a symlink to another directory at `~/.agents/skills/<name>`; the
doctor recommends `agentbox skills install --force`, which backs up the link or
blocker entry itself, recreates the skill directory, and leaves the symlink
target untouched. When a template problem is reported without a usable
canonical `SKILL.md`, the advice uses `agentbox skills install`, or `agentbox
skills install --force` for modified and unreadable templates, because
`update` skips a missing or unreadable skill.
