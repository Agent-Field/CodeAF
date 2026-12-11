---
kind: fixed
title: codeaf do can look at images when its model sees them
pr: 3084
surface: [engine]
---

A `codeaf do` worker now looks at images the same way a chat does. On a
connection whose model accepts images, such as GLM-5.4 on Z.ai, it gets
`view_image` and can check a screenshot it just took. Before, it had no way to
look, even though the same model could see in chat. `read_document` on Z.ai now
says that Z.ai does not support OpenRouter's file-parser plugin, instead of
reporting a missing API key.
