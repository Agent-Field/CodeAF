# Change entries

## One entry per pull request

Every pull request into `dev` carries a file in `docs/changes/unreleased/`.
Use the pull request number in both `<pr>-<slug>.md` and the `pr:` field.
The release link points to that pull request. If you draft an entry before
opening the PR, rename the file and update `pr:` once you know the PR number.
For PR #82, create and validate the entry with these commands.

```sh
make changelog-new PR=82 KIND=changed SLUG=example-change
make changelog-check
```

```yaml
---
kind: changed
title: Describe the resulting behavior
pr: 82
surface: [chat, docs]
invalidates: []
---
```

`make changelog-check` checks the format and agreement between the filename
and the field. CI also checks every new entry against the actual PR number.
To run that check locally for PR #82 against dev, commit your entry and run
`go run ./cmd/codeaf-changes check --pr 82 --base origin/dev`. The check
compares additions since the merge base with HEAD. Existing entries keep
their own numbers. Only historical entries listed in
[`unnumbered.txt`](../../cmd/codeaf-changes/unnumbered.txt) may lack one.

Kinds are `added`, `changed`, `renamed`, `fixed`, `removed` and `internal`.
Optional surfaces are `chat`, `engine`, `resident`, `remote`, `build`, `docs`,
`app` and `factory`.

- `app` is the desktop app and its backend, `codeaf app`.
- `factory` is the Factory: its jobs, pipelines and repositories.
Keep the title under 100 characters without a trailing full stop. Explain any
necessary limits in a short body.

## Changed assumptions

Use `invalidates` for specific claims about behavior that changed. State what
used to be true and what is true now, in complete sentences ending with a full
stop and at least 25 characters long. Leave the list empty when no prior claim
needs correcting. Read recent entries before relying on earlier documentation.

For housekeeping with no user-facing change, `kind: internal`, a title and
the PR number are sufficient. For a comment typo, the `no-changelog` label
waives the requirement to add an entry. CI still checks any entries you add.
Documentation changes normally need entries.

## Release notes

Roll up entries on a contribution branch and merge through a pull request to
`dev` before promotion:

```sh
make changelog-preview VERSION=v0.2.0
make changelog VERSION=v0.2.0
```

The roll-up writes `CHANGELOG.md` and consumes the included fragments. Keep
release section headings intact: `codeaf-changes notes <tag>` reads them for
release notes. Oversized notes retain every headline and link to the changelog
for the full record. See [promotion.md](promotion.md).
