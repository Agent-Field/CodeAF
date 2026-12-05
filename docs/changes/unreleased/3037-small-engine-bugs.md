---
kind: fixed
title: exec hides its scratch folders from git status when it can, and phone serve holds its home
pr: 3037
surface: [engine, chat, app, docs]
invalidates:
  - "`codeaf exec` left its recorder, job logs and spilled output (`.codeaf/trace/`, `.codeaf/jobs/`, `.obs/`) as untracked files in the person's git repository, and docs/HEADLESS.md told people to point --dir away from a repository they wanted left clean. The folders still land in --dir, and exec can add rules for those folders in a git repository when its exclude file can be written."
  - "`codeaf phone serve` only looked at the app's lock and let go at once, so an app started afterwards ran a second engine on the same home. It now holds the lock for as long as it runs, and an app opened on that home stops at once and says `codeaf phone serve is running on this computer; stop it, then open the app again.` instead of waiting and saying another app is still closing."
  - "`codeaf phone serve --home <dir>` applied the folder after the default home had been read for the legacy-folder adoption, the first look at the root and the usage choice. It is now read at the very start, as `codeaf app --home` is."
---

Three small bugs, one commit each. The invite form `codeaf phone --home` still applies its folder late.
