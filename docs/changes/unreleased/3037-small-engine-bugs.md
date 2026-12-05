---
kind: fixed
title: exec stops dirtying git status, name:latest models can be chosen, and phone serve holds its home
pr: 3037
surface: [engine, chat, app, docs]
invalidates:
  - "`codeaf exec` left its recorder, job logs and spilled output (`.codeaf/trace/`, `.codeaf/jobs/`, `.obs/`) as untracked files in the person's git repository, and docs/HEADLESS.md told people to point --dir away from a repository they wanted left clean. The folders still land in --dir, but in a git repository exec now lists exactly those folders in the repository's info/exclude, so `git status` shows only what the worker changed."
  - "An Ollama model reported as `name:latest` or `name:8b` could not be chosen for any role, because the tier gate treated every colon suffix that was not low, medium or high as a mistyped thinking level, and the manual said every other suffix is refused. A suffix that reads as a level but is not one (off, max, none, xhigh, mid, a typo such as hgih) is still refused with the same sentence; every other suffix stays part of the model id."
  - "`codeaf phone serve` only looked at the app's lock and let go at once, so an app started afterwards ran a second engine on the same home. It now holds the lock for as long as it runs, and an app opened on that home stops at once and says `codeaf phone serve is running on this computer; stop it, then open the app again.` instead of waiting and saying another app is still closing."
  - "`codeaf phone serve --home <dir>` applied the folder after the default home had been read for the legacy-folder adoption, the first look at the root and the usage choice. It is now read at the very start, as `codeaf app --home` is."
---

Four small bugs, one commit each. The invite form `codeaf phone --home` still applies its folder late.
