---
kind: fixed
title: The Linux fence probe checks mounts before reporting full isolation
pr: 9999
surface: [factory, engine, docs]
invalidates:
  - "Was true: Landlock and namespace creation alone gave a runner a full fence reading even when AppArmor denied mounts. Is true: full also requires the fence's mounts to succeed in a throwaway namespace."
---

`codeaf sessionhost probe` now tries private, bind, tmpfs and read-only mounts.
A denial leaves `fence_mode` at `landlock` and `mount_error` names the operation
and errno. The runner refuses the factory step with the same reason before
running a command. Hosted chats can still use Landlock alone.
