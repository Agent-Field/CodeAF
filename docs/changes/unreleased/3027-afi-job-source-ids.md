---
kind: fixed
pr: 3027
title: An Afi agent channel that reads the calendar no longer lists it as missing when Google is connected
surface: [app]
---
Drafting and steering an agent channel now choose its sources from one list of source ids, the same ids the app
reports as connected, so a calendar job with Google connected shows no missing source. Jobs saved under the older
spelling ("calendar") still read as connected. `afieval -runs 2` now fails the gate when two replays of the recorded
triage differ beyond their minted ids, and scoring no longer depends on those ids.
