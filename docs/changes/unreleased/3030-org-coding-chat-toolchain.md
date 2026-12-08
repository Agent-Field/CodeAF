---
kind: changed
title: The organization image gives hosted coding chats Node, npm, Go and make
pr: 3030
surface: [build]
invalidates:
  - "Was true: a hosted chat's sandbox (the codeaf image's runtime) carried python3, git, curl and openssh-client only, so a chat could not build or test a Go or JavaScript project or run a Makefile. Is true now: the runtime stage also installs make, nodejs and npm from Debian bookworm and copies Go from the digest-pinned Go image, linked into /usr/local/bin so a chat's fixed PATH finds it."
---

The server and the runner run from the same image and carry the same tools.
The image leak gate skips the copied Go tree (`/usr/local/go`) as it skips the
Python and Perl standard libraries: it is public and holds example keys and
addresses in its sources and test data. There is still no `pip` or `pytest`.
