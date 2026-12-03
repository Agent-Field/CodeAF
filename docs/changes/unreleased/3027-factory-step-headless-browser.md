---
kind: added
title: A Factory step can take screenshots and measure fps with a headless browser inside its sandbox
pr: 3027
surface: [factory, engine]
invalidates:
  - "Was true: a Factory step could not start a browser inside its sandbox on a Mac (Chrome's launch needs its own Mach rendezvous service), and the proof tool told a step a visual claim with no browser cannot be shown, so proofs reported screenshots and fps as impossible. Is true now: the step's fence allows exactly that one Chromium rendezvous service name and process info within the same sandbox, nothing else; `codeaf browser shot PAGE OUT.png` and `codeaf browser fps PAGE` run the computer's Chrome, Chromium or Playwright Chromium headless with its profile in the step's temp folder, open only files and localhost, and stop it with its whole process group after 60 seconds or 2 GB. A step's brief names the helper as `\"$CODEAF_CLI\" browser …` whenever a browser is installed, and `cannot_show` no longer suggests that a visual claim needs no attempt."
---

On a Mac the browser composites in software (`--disable-gpu-compositing`): inside the step sandbox the GPU process could not allocate an IOSurface, so `browser shot` failed while `browser fps` worked.
