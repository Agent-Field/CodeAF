<div align="center">

<a href="https://agentfield.ai/codeaf?utm_source=github-readme&utm_medium=readme&utm_campaign=codeaf-readme&utm_content=team-banner&utm_id=codeaf-readme-banner"><img src="assets/readme/team-banner.webp" alt="CodeAF and WorkAF, opening soon as open source. Rethink work: people and agents, one team. Sheets, canvases, pipelines on AgentField, a shared knowledge base, a software factory and much more, with agents working beside your team. Runs on your model and your tokens: Nemotron, Kimi, GLM, DeepSeek, Qwen, MiniMax, Inkling or any model." width="100%"></a>

<br>

<a href="LICENSE"><img alt="Apache 2.0" src="https://img.shields.io/badge/license-Apache%202.0-0A0B0D?style=flat&labelColor=1D2024&color=D4A24A"></a>
<a href="https://github.com/Agent-Field/codeaf/releases"><img alt="release" src="https://img.shields.io/github/v/release/Agent-Field/codeaf?style=flat&labelColor=1D2024&color=0A0B0D"></a>
<a href="https://github.com/Agent-Field/codeaf/stargazers"><img alt="stars" src="https://img.shields.io/github/stars/Agent-Field/codeaf?style=flat&labelColor=1D2024&color=0A0B0D"></a>
<a href="https://discord.gg/aBHaXMkpqh"><img alt="Discord" src="https://img.shields.io/badge/discord-join-0A0B0D?style=flat&labelColor=1D2024&logo=discord&logoColor=F2EFE9"></a>
<img alt="early preview" src="https://img.shields.io/badge/status-early%20preview-0A0B0D?style=flat&labelColor=1D2024&color=D4A24A">
<img alt="one binary, darwin linux windows" src="https://img.shields.io/badge/one%20binary-darwin%20%7C%20linux%20%7C%20windows-0A0B0D?style=flat&labelColor=1D2024">

<p>
<a href="#install">Install</a> ·
<a href="#one-window-for-every-project">One window</a> ·
<a href="#what-a-factory-is">What a factory is</a> ·
<a href="#subharnesses-specialists-built-for-one-job">Subharnesses</a> ·
<a href="#benchmarks">Benchmarks</a> ·
<a href="#headless-is-the-other-front-door">Headless</a> ·
<a href="docs/GUIDE.md">Guide</a>
</p>

</div>

**Frontier-grade coding on open models, at a fraction of the cost.**

CodeAF is a coding harness built for open models, to get the most out of every
dollar. It is also a different way to work once more than one thing is going on:
instead of three terminals of agents with you in the middle, one window where you
hand work off, see what is moving across every project, and step in only where
your judgment is needed. A factory, on your own machine, and the more you hand it
the more it does.

**#1 on DeepSWE** of ten coding harnesses on the same model, ahead of Claude Code,
Codex, OpenCode, Kilo and DeepSeek's own harness, at the lowest cost per solved
issue ([benchmarks](#benchmarks)).

Written in Go as one small binary, with nothing else to install or run. Apache
2.0. By [AgentField AI](https://agentfield.ai/?utm_source=github-readme&utm_medium=readme&utm_campaign=codeaf-readme&utm_content=byline&utm_id=codeaf-readme-byline).

> **Early preview.** CodeAF is young and moving fast. Expect rough edges, and tell
> us where you hit them on [Discord](https://discord.gg/aBHaXMkpqh) or in an [issue](https://github.com/Agent-Field/codeaf/issues).

<img src="assets/readme/screens/overview.webp" alt="From one chat to a factory: a chat, the tasks it fanned out into (14 chats, 35 subtasks), home showing every project on the machine, and a question waiting on your answer" width="100%">

https://github.com/user-attachments/assets/bc87e460-17b1-4d7a-8c69-284b524ea194

<sub>Real speed, with sound. The three tasks run live on DeepSeek V4.1 Flash; the other projects and the large task tree are a seeded demo machine.</sub>

## Install

```bash
curl -fsSL https://agentfield.ai/get/codeaf | bash
codeaf
```

<details>
<summary>Pin a version, or build from source</summary>

The script puts the release binary for your platform in `~/.codeaf/bin`. To
pin a version, give it a tag from the
[releases page](https://github.com/Agent-Field/codeaf/releases), where the
assets and checksums also live:

```bash
curl -fsSL https://agentfield.ai/get/codeaf | VERSION=<tag> bash
```

To build it yourself: `git clone`, `make build`, `bin/codeaf`
([guide](docs/GUIDE.md#install)).

</details>

On first start it connects OpenRouter in your browser, or takes a key. Codex signs in
a ChatGPT plan from `/connect` or `codeaf connect codex`; DeepSeek, GLM, Kimi, MiniMax,
Qwen and OpenCode Go take keys; Ollama needs none.

## One window for every project

An agent that lives in one folder means a terminal per repository, and a tmux
layout to remember which is which. CodeAF is one window.

`home` lists every project and conversation on the machine. `enter` opens any
of them in a tab, and the one you left keeps streaming with its tasks still
running. `tab` flips back. `alt+k` jumps to any conversation, open or closed.
Each keeps its own approval rules, models and spend limit.

<img src="assets/readme/screens/projects.webp" alt="One window, every project: the tasks page listing work from codeaf, pricing-site and infra in one tree, a preview of the selected task with its files, branch, cost and 1 accept or 2 not right, and three projects open as tabs" width="100%">

`home` answers what needs you, what is unread, what is running and what it
cost, for all of them at once. A digit answers a question from its row.

<img src="assets/readme/screens/home.webp" alt="Home in two columns: needs you, unread, where you were and running on the left; projects, spend and since you left on the right (the current Home adds standing)" width="100%">

## Talk, and it becomes tasks

Say what is wrong the way you would to a colleague. Name three things in one
message and each can become its own task, in its own copy of the repository, on
its own branch. The conversation stays yours while they run, and the rail beside it
shows every task and its subtasks.

```text
 › three more while you are on it: the retry test fails one run in five on CI,
   the pricing page wraps mid word on phones, and the deploy key expires friday
```

<img src="assets/readme/screens/conversation.webp" alt="One chat, a tree of tasks: a conversation that handed out four bug fixes, with its task rail beside it showing each task, its subtasks and which ones wait on your call" width="100%">

Work that passes its check lands on your branch by itself, never on `main`,
`dev` or a release branch. Work nothing could check waits under `unread`:
`1` accept, `2` not right.

<img src="assets/readme/screens/tasks-tree.webp" alt="Every task is a tree you can open: the tasks page with a task family unfolded, subtasks marked done, your call and incomplete" width="100%">

## What a factory is

Agents run by hand got fast, but the scheduling, checking and merging stayed
with you.

<img src="assets/readme/how-work-changes.webp" alt="one agent: one line on you, you wait. several agents by hand: ten lines on you, you schedule, merge and check. a factory: one line out, one line back." width="100%">

A factory is the third picture: one line out, one line back.

- **It does the middle.** It sizes the work, splits it, runs the parts where
  they cannot collide, tests what came back and merges what passed.
- **It asks only when it must.** A question waits under `needs you`, from every
  project. Everything else it decides, writes down, and carries on.

<img src="assets/readme/screens/question.webp" alt="It asks only when it must: a question panel asking which store the spend ledger should sit on, three options, SQLite recommended with the reason" width="100%">

## Subharnesses: specialists built for one job

Build a change, review a pull request, or audit local code. Each built-in specialist has a process for its own job and runs as a task beside your conversation. Open its task to follow the work or stop it; its result comes back to the chat. The built-in specialists run on macOS and Linux, with no extra specialist installation.

| Specialist | Try it in the chat | What comes back |
| --- | --- | --- |
| [senior-dev](https://agentfield.ai/docs/codeaf/senior-dev): coding changes | `/senior-dev fix the retry bug and add tests` | A submitted change and the project's build and test results, or an explanation of what could not be checked. In git, it works in a private copy on its own branch. |
| [sec](https://agentfield.ai/docs/codeaf/sec): local security audits | `/sec changes since main` | Security findings with evidence and suggested fixes; Markdown, JSON and SARIF reports. Use `/sec` alone for the whole repository. |
| [review](https://agentfield.ai/docs/codeaf/review): GitHub pull requests | `/review owner/repo#123 focus on retries` | Findings with file locations, reasons, suggested fixes and review coverage; Markdown and JSON reports. |

**review** is imported from [PR-AF](https://github.com/Agent-Field/pr-af), and **sec** from [SEC-AF](https://github.com/Agent-Field/sec-af), under their codeaf command names. Both read source code without running your tests, build, app or exploits. They leave your code unchanged; posting a review or fixing findings is a separate action you request. Read the report's coverage and any incomplete analysis before acting on it. As always, it's important to note that a lack of findings does not and can not guarantee a lack of security problems.

The [coding benchmark below](#benchmarks) measures senior-dev. PR-AF publishes its own [Martian Code-Review-Bench results](https://github.com/Agent-Field/pr-af#benchmark-position); those are results for the original project, not a measurement of codeaf's imported review specialist.

**Your own saved programs:** ask codeaf to design a harness for recurring work, such as triaging flaky tests. Review and approve its design, then open `/subharness` to run it again. See [Saved shapes of work](internal/manual/chat/saved-shapes-of-work.md).

## Benchmarks

<img src="assets/readme/benchmark-deepswe.webp" alt="First on DeepSWE: senior-dev, CodeAF's developer subharness, solved the most tasks (54.9%) at the lowest cost per solved task (1x). Every other harness solved less and paid more per solve: mini-swe-agent 1.9x, codex 2.1x, pi 2.4x, claude-code 3.4x, omp, kilo and opencode about 4.5x, muse-code 11.3x, deepseek-harness 26.6x." width="100%">

`/senior-dev`, CodeAF's developer subharness, against nine other coding harnesses
on the same model, DeepSeek V4 Flash: real GitHub issues from DeepSWE, graded
by the official verifiers. It solved the most issues and paid the least for each
one it solved.

Every number, every task and the tested versions:
[docs/benchmarks/deepswe](docs/benchmarks/deepswe/).


## How codeaf compares

codeaf is built to run many agents at once, not one. A single native Go binary
runs every task in its own isolated copy of the repository, each on a crew of
models with a planner and a checker, from one terminal. On DeepSWE, with every
harness on the same model (DeepSeek V4 Flash), senior-dev solved 62 of 113 issues
(54.9%), first of ten harnesses, at 39.9 cents per solved issue.

| | Built for | Where codeaf differs | DeepSWE, on DeepSeek V4 Flash |
| --- | --- | --- | --- |
| [Claude Code](https://agentfield.ai/compare/codeaf-vs-claude-code) | Anthropic's agent for Claude models | Any model, a different one per seat, and many tasks running at once | 16 solved, 3.4x cost per solve |
| [Codex CLI](https://agentfield.ai/compare/codeaf-vs-codex-cli) | OpenAI's agent, one session per terminal | Many tasks at once from one window; the same Codex plan can be one of its models | 51 solved, 2.1x cost per solve |
| [OpenCode](https://agentfield.ai/compare/codeaf-vs-opencode) | One agent session, with subagents, in a TypeScript app on the Bun runtime | One native Go binary built to manage many agents at scale, each task isolated on its own branch | 30 solved, 4.8x cost per solve |
| [OpenHands](https://agentfield.ai/compare/codeaf-vs-openhands) | One sandboxed agent per conversation, each in its own Docker container, behind a web UI | Many agents from one terminal process, with no container to start per agent | Not in the comparison |

Task by task, against every harness: [DeepSWE head to head](https://agentfield.ai/benchmarks/deepswe-head-to-head).

## The right model for each call

One session, many models. The model you talk to is one seat. Every task you hand
off runs on a crew of three more, picked for that task from what kind of work it
is — a bug fix, a complex fix, open-ended work, or something else:

| seat | what it does |
| --- | --- |
| worker | does the work. Most of the bill. |
| planner | plans runs and designs subharnesses |
| checker | checks finished work before it lands |

The crew is auto by default. Each seat is scored from its catalog metadata by
learned weights, moved by how this install's own tasks ended, over every model your
connected providers serve. `/crew` shows it: the seats, the allowed models, the
providers, a per-task limit ($5 unless set) and an optional daily cap, and today's
spend. `/crew pin checker <model>` pins one seat, `/crew models open` limits every
seat to open-weight models, and `/task --best` or `/task --cheap` moves one task.
Each task says its crew and what it cost against the estimate, and `/redo
stronger` runs it again a step up. Two cheap rows, reflex and small work, take
the small calls you did not type: memory, titles, digests, the safety gate.

Every finished task is graded by the check it already had to pass, and each
request goes to the provider that has been fastest for that kind of call.
`codeaf models` prints the ratings.

<img src="assets/readme/screens/models.webp" alt="The right model for each call: the spend page showing what ran it, by model and role: glm-5.3, deepseek-v4-flash and qwen3.8-27b with calls, tokens and dollars" width="100%">

Providers built in: OpenRouter, DeepSeek, GLM, Kimi, MiniMax, Qwen, OpenCode Go,
Codex through a ChatGPT plan, Ollama and any OpenAI-compatible endpoint.

## Model Pool

Installs can pool what they have measured about models. It is off by
default. Turn it on with `model_pool = on` in settings or
`CODEAF_MODEL_POOL=on`. When enabled, what an install sends is computed, text-free numbers about the models
it ran (role, model, a number, which model judged, door, size bucket, day) under
a per-install nonce, never code,
prompts, paths or an identity, and `codeaf pool status` shows exactly what is
waiting to go. Turn it off with `model_pool = off` on the settings sheet or
`CODEAF_MODEL_POOL=off`; `read` uses the pool and sends nothing, and
`CODEAF_TELEMETRY=off` caps it at `read` along with the usage counts. The relay
publishes a signed index of what the installs measured. The index is mirrored on the `model-pool` branch at
`pool/index.json`. See [the relay guide](docs/relay.md) for running your own.

[![pool updated](https://img.shields.io/github/last-commit/Agent-Field/CodeAF/model-pool?label=pool%20updated)](https://github.com/Agent-Field/CodeAF/tree/model-pool)

## Automations

Reminders, scheduled work and watches are one thing, and you set them up by
saying them. "Remind me at 6 to leave." "Every Monday at 9, draft the weekly
update." "Tell me when CI on main goes red." A card shows exactly what will run,
when, and what one run may spend; `1` saves it. They run while codeaf is open,
anything missed while it was closed runs once when it opens, and `/automations`
shows each one with its history. A rule for all future work — "never commit
straight to main here" — is a memory marked always.

## Headless is the other front door

The same factory, with the conversation removed, for CI, cron, scripts and
benchmark harnesses.

```bash
codeaf do "bump every dependency whose changelog is worth reading" --timeout 30m --json
```

`do` takes your brief byte for byte, plans, runs and checks it, and prints one
JSON object and an exit code. Where the conversation would ask, it takes its
best answer and records the assumption. `exec` runs one worker with no plan;
`run` executes a plan you edited. [The contract](docs/HEADLESS.md).

## Run it on your dev box, drive it from anywhere

Most agents on a remote box mean ssh, tmux, and a terminal that lags on every
key. CodeAF splits in two instead. The screen runs on the machine in front of
you. The conversation runs on the machine that owns the work, and `home` shows
that machine: its projects, tasks and automations.

<img src="assets/readme/anywhere.webp" alt="one conversation on devbox; your terminal on the same machine, your laptop over ssh, and your phone from a mobile terminal over ssh all attach to it" width="100%">

```bash
codeaf chat --host devbox    # your own ssh: config, keys, jump hosts. nothing to install there but codeaf
```

- **Typing never waits on the network.** Drawing the screen makes no round
  trip. Pressing enter makes one.
- **Close the lid, the work keeps going.** The conversation lives on devbox. A
  dropped link redials for five minutes, a question asked while you were away
  is still waiting when you come back, and desk and laptop can watch the same
  turn.
- **Files cross both ways.** Paste a screenshot or drop a file and it lands on
  devbox. Click a path in a reply and it opens here, in your own editor.

On your phone there is no app to install. ssh in from any mobile terminal, run
`codeaf` in the project, and it joins the same live conversation, folded to fit
the screen.

<img src="assets/readme/screens/phone.webp" alt="Native in the terminal on your phone: CodeAF home at phone width inside a mobile terminal over ssh, beside the same home on a wide screen" width="100%">

Still local over a connection: spend, search and memory. Reaching a machine
with no ssh at all, through a relay and a pairing code, is built and switches on
when the hosted relay does. [How it works](docs/REMOTE.md).

## Run it for a team: an organization

An organization is a codeaf server your company hosts. People join it from the desktop app, keep their work in a
separate organization account, and run their chats on the organization's machines: every chat in its own sandbox,
private until its owner shares it, with the model key and git access kept out of the chat. One `docker compose up` in
[`deploy/org`](deploy/org/README.md) brings up the server, the AgentField control plane, SWE-AF and PR-AF.
[What an organization is, and a ten-minute path to a first hosted chat](docs/organizations.md).

## What a copilot does, and what CodeAF does

| | a copilot | CodeAF |
| --- | --- | --- |
| where you work | one window, one repository | every project on the machine, from one control room |
| what you do | watch it type | describe work, answer what needs you, decide what lands |
| what runs | one model, one thread | six seats chosen per call, and subharnesses built for one job |
| how long it lasts | one session | conversations and tasks that outlive the window, automations on a clock |
| without you | it stops | headless, automations, a phone in your pocket |

## Performance benchmark

One Go binary, 53 MB on disk: up to 21x smaller than the field.

|                          | CodeAF  | claude         | heaviest rival measured |
| ------------------------ | ------- | -------------- | ----------------------- |
| On disk                  | 53 MB   | 224 MB, 4x     | 1.1 GB, 21x (omp)       |
| RAM per added session    | 27 MB   | 216 MB, 8x     | 653 MB, 24x (opencode)  |
| 16 idle sessions         | 507 MB  | 3.5 GB, 7x     | 10.5 GB, 21x (opencode) |
| Peak during one turn     | 122 MB  | 421 MB, 3.4x   | 1.0 GB, 8x (opencode)   |
| Resume a 50-turn session | 145 ms  | 392 ms, 2.7x   | 3.0 s, 20x (opencode)   |

Sixteen of ours fit in half a gigabyte; claude's fourth tab alone needs more.


## Docs

- `codeaf manual`, or `alt+.` for the key map. The manual ships in the binary and the chat reads it too.
- [Guide](docs/GUIDE.md): every flag, key, slash command and exit code.
- [Documentation map](docs/README.md): product manuals, developer architecture, contracts and history.
- [Organizations](docs/organizations.md): host one for your team, or join one; [`deploy/org`](deploy/org/README.md) is the operator's walkthrough.
- [Contributing](CONTRIBUTING.md): setup, validation and pull requests.

## Telemetry

codeaf sends anonymous usage counts to AgentField, on by default.

- **Sent:** version, OS, mode (chat or task), session counts, errors, and total
  tokens used — as counts and bands, under a random per-install id.
- **Never:** anything about you or your work. No prompts, code, file names,
  paths, repo names, keys, email, IP address, machine name, or model names.
- **Turn off:** the `telemetry` switch in the chat's `/settings`,
  `CODEAF_TELEMETRY=off`, or `DO_NOT_TRACK=1`. Any one of them stops every
  stream, the Model Pool's rows included.
  The `/settings` switch stops sending immediately; turning it back on takes
  effect the next time codeaf starts.

This page and [docs/TELEMETRY.md](docs/TELEMETRY.md) are the whole disclosure:
the product itself prints no notice and has no telemetry command. The document
lists every field, when it is sent, and every way to turn it off, and a test
holds it to the code.

Built by the [AgentField](https://github.com/Agent-Field/agentfield) team.
