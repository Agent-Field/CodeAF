---
kind: fixed
title: Hosted runners can run the tests of a Go project that uses cgo
pr: 3160
surface: [factory, build]
---

The org image (`deploy/org/codeaf.Dockerfile`), which the hosted runners and
hosted chats run in, now carries `gcc` and `libc6-dev`. Without a C compiler Go
builds with cgo off, so a project that links C (for example SQLite through
`go-sqlite3`) could not build its tests on a hosted runner, and a factory job's
test step stopped as not green although the change's own tests passed.
