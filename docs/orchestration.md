---
layout: docs
title: Optional orchestration
permalink: /orchestration/
nav_sections:
  - title: Install the host skills
    id: install-the-host-skills
  - title: Configure this project
    id: configure-this-project
  - title: Start the controller
    id: start-the-controller
  - title: Follow and resume work
    id: follow-and-resume-work
  - title: Detailed reference
    id: detailed-reference
---

Use orchestration when a task benefits from a planned issue-to-PR workflow
with separate workers, verification, and independent review. Individual
AgentBox runs do not require it. See [the ADLC guide]({{ '/adlc/' | relative_url }})
for the stages and execution boundaries.

## Install the host skills

Run this on the host where your coding assistant runs:

```sh
agentbox skills install
agentbox skills list
```

Restart the assistant session so it discovers the installed roles. The same
AgentBox binary should install the skills and execute their commands.

## Configure this project

Ask the host assistant to run the [configuration prompt]({{ '/prompts/' | relative_url }}#coordinate-a-development-workflow).

The skill collects the required choices and shows the proposed configuration
before saving. Project scope is an entry in the user-owned registry at
`$AGENTBOX_HOME/orchestration.yaml`, not a file in the repository.

Confirm that every intended workflow step resolves to the runtime `agentbox`.
Orca workers and workers that a coding assistant launches itself, outside an
AgentBox sandbox, are separate execution choices. AgentBox workers use a
profile and model and do not expose an effort control.

Prepare [the repository environment]({{ '/repository-setup/' | relative_url }})
before dispatching AgentBox workers. The host also needs GitHub CLI access to
the target repository for the current tracker adapter.

Inspect the saved registry with:

```sh
agentbox orchestrator config validate
agentbox orchestrator config show --project /absolute/path/to/repository \
  --remote https://github.com/OWNER/REPOSITORY.git --json
```

Use your actual checkout path and origin URL. The JSON reports the effective
choices and their sources.

## Start the controller

Assign the installed `agentbox-orchestrator` role explicitly:

| Coding assistant | Assignment |
| --- | --- |
| Claude Code | Start `claude --agent agentbox-orchestrator`. |
| OpenCode | Select `agentbox-orchestrator` as the primary agent, or use `opencode run --agent agentbox-orchestrator`. |
| Codex | Ask the top-level session to use the `agentbox-orchestrator` custom agent. |

Then give the assigned controller the issue:

> Take issue 42 to a merged pull request with the orchestrator flow. Use the existing configuration.

Use this prompt when you intend to authorize the complete issue-to-merge
workflow. Without “use the existing configuration”, the skill displays the
resolved selections and requests approval before starting.

## Follow and resume work

The controller reports the current stage, the worker it started, the worktree,
commit, and outcome. For AgentBox workers, use Fleet or the CLI to inspect
their runs; the issue and PR carry the workflow record and evidence.

To continue an interrupted issue, use the [resume prompt]({{ '/prompts/' | relative_url }}#coordinate-a-development-workflow).

Each stage saves its result under `$AGENTBOX_HOME/orchestrator/<workflow-id>/`. A stage is not complete until that file exists and is non-empty. When work resumes, the controller reads the saved result to build the next stage instructions; it does not depend on the previous worker session. Verification and review still happen before merge.

## Detailed reference

- [Configuration commands and schema]({{ '/cli-reference/orchestrator/' | relative_url }})
- [Skill installation and role reference]({{ '/cli-reference/skills/' | relative_url }})
- [Full workflow contract](https://github.com/dmartinol/agentbox/blob/main/internal/skills/agentbox-orchestrator/SKILL.md)
- [Prompt cookbook]({{ '/prompts/' | relative_url }})

Role permission matrices, state schemas, finding severity rules, forge
capabilities, runtime-specific launch paths, and templates belong in these
references rather than in the project introduction.
