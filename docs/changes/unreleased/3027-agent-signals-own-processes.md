---
kind: fixed
title: An agent may signal only the processes it started
pr: 3027
surface: [engine]
invalidates:
  - "Was true: an agent's kill, pkill or killall could reach any process of the user, and a Factory Task delegate proposed killing another session's thirty-hour-old `npm exec playwright install chromium` as its hung job. Is true now: every session's commands carry a marker of their own (CODEAF_AGENT_RUN, beside the Factory step and job markers and a delegate's run marker); a kill of a named pid, a negative process group, `-1`, or a pkill/killall pattern that matches a process neither carrying one of the agent's markers nor descending from one that does is refused before it runs, naming the pid and its command line. This holds at the session gate under any policy, in the senior-dev delegate and in the exec toolbox's sh. A pid the command only computes (`kill $PID`, `xargs kill`) is not judged; a person's own `!` command is unaffected."
---
