# AgentBox

[![CI](https://github.com/dmartinol/agentbox/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/dmartinol/agentbox/actions/workflows/ci.yml)
[![Latest stable release](https://img.shields.io/github/v/release/dmartinol/agentbox?label=latest%20stable%20release)](https://github.com/dmartinol/agentbox/releases/latest)

**Sandboxed agentic development for your Git repositories.**

AgentBox lets coding agents work on your project inside local OpenShell
sandboxes backed by Podman. Give an agent a development task, follow its work
through the CLI or web GUI, and bring the changes back for review.

Use it to investigate code, implement features, fix defects, run project checks,
and review changes. Codex, Claude Code, and OpenCode use the model provider and
project environment you configure.

AgentBox is an experimental OpenShell utility, not a supported product release.

## Quick tour

The animated tour uses sample data and shows the current Fleet and Setup
layout, including the Add host dialog for a blocked network request.

<p align="center">
  <img src="docs/screenshots/flow.gif" alt="Animated AgentBox tour: monitor the fleet, configure profiles and projects in Setup, start an agent from a prompt, run it in the project workspace, inspect a sandbox network denial, and add the blocked host to the run policy" width="100%">
</p>

## Install

Install the latest stable release with Go 1.26+, or use `@main` for changes
that have not been released yet:

```sh
go install github.com/dmartinol/agentbox/cmd/agentbox@latest
export PATH="$(go env GOPATH)/bin:$PATH"
agentbox doctor
agentbox gui
```

Tagged binaries are on [GitHub Releases](https://github.com/dmartinol/agentbox/releases).
Running agents also needs Git, Podman, the OpenShell CLI, a running OpenShell
gateway, and a model provider; building agent images needs Node.js and npm.

## Get started

Follow [Getting started](https://dmartinol.github.io/agentbox/getting-started/)
for the canonical first-run procedure. After setup, try:

```sh
agentbox agent start --project demo --profile codex-gateway \
  --gateway openshell --name fix-tests \
  --prompt "Investigate and fix the failing tests. Run the relevant checks."

agentbox agent list
agentbox agent diff RUN_ID
agentbox agent sync RUN_ID
agentbox agent delete RUN_ID
```

Replace `RUN_ID` with the ID printed at startup.

## Documentation

- [Getting started](https://dmartinol.github.io/agentbox/getting-started/) — first task and results.
- [Repository setup](https://dmartinol.github.io/agentbox/repository-setup/) — tools, checks, and allowed hosts.
- [ADLC guide](https://dmartinol.github.io/agentbox/adlc/) — plan, change, verify, and review.
- [Optional orchestration](https://dmartinol.github.io/agentbox/orchestration/) — coordinate an issue-to-PR workflow.
- [Example prompts](https://dmartinol.github.io/agentbox/prompts/) — copy prompts for your host assistant.
- [CLI reference](https://dmartinol.github.io/agentbox/cli-reference/) — commands and options.
- [OpenShell architecture](docs/openshell-architecture.md) — runtime, policies, credentials, and sync.
- [Contributor guide](https://dmartinol.github.io/agentbox/contributing/) — build and check the project.
- [Contributor instructions](AGENTS.md) — scope, architecture boundaries, and required checks.

## License

[Apache License 2.0](LICENSE).
