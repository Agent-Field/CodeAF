---
kind: fixed
title: Moving a Personal canvas to an organization works without bundled assets
pr: 3047
surface: [factory]
invalidates: []
---

The organization server passes an empty asset list to canvas-core instead of
null. Pictures uploaded separately can follow the imported canvas.
