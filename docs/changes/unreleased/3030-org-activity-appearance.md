---
kind: added
title: A person's activity history and profile appearance are kept on the organization's server
pr: 3030
surface: [engine, app]
invalidates: []
---

`factory.org_activity {before?, before_id?}` answers `{notices, more}` and
`factory.org_activity_update {read?, notices?}` marks or adds notices (word
`org_activity`). A notice is kept 90 days, names only what its reader can open,
and one dated more than a day ahead is refused with its batch.

`factory.org_profile_appearance` and `factory.org_profile_appearance_set
{screen_name, badge_hue}` (word `org_profile_appearance`) read and save the
signed-in person's screen name and badge colour, and each person the server
lists then carries `screen_name` and `badge_hue`.

Both words are said in hello and in the organization's `GET /v1/features`; a
window offers either on a connection when both say it.
