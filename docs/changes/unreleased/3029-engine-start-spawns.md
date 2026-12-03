---
kind: changed
title: codeaf app starts fewer processes before it says hello and gives its start-up memory back
pr: 3029
surface: [app, engine]
invalidates:
  - "Was true: every codeaf process on a home (the app's engine, the clock, each window's engine) asked the furrow engine eleven questions as eleven process starts, one after another, before it could say whether chats can be moved, and read the whole embedded furrow archive into memory just to find the installed engine. Is true now: a yes is remembered beside the engine under its path, size, modification time and the questions asked (a no is never remembered), a start that has to ask runs the eleven questions at once with the same verdict, and the installed engine is found by streaming the archive's hash, so the engine file keeps the name it always had."
  - "Was true: the app's engine and the clock held the heap their start-up had grown to for as long as they waited for a person, which was the high-water mark of opening the stores and decoding the model list. Is true now: three seconds after start, once, each hands back what it holds beyond its live heap when that is at least 8 MiB; no ticker runs, and nothing a person can see changes."
---

`scripts/engine-startup-probe.py` measures a start (time to hello, resident memory
split into anonymous and file-backed, idle CPU, children, goroutines) against a
throwaway home, so a change to either can be compared on one command.
