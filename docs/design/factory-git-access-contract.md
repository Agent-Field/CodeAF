# Factory git access: what a reasoner node needs to run as the job's member

Status: the engine side is in place. SWE-AF and PR-AF need the change below
before their git and GitHub calls run as the member who started the job.
Until then they keep using the `GH_TOKEN` their container is given.

## Why

On an organization server, each Factory job runs as the member who started
it. The server runner already does this for its own git and GitHub calls: they
go through the job's doors on the organization server, which call GitHub with
that member's own GitHub access, for the job's repository only, and record
each call. A reasoner node (SWE-AF, PR-AF) that clones and pushes with a
shared `GH_TOKEN` acts as whoever owns that token instead.

## What the engine sends

A reasoner opts in by declaring an input field named `git_access` of type
`object` in its input schema, the same way it declares `model_access` (a
string) to receive the job's model access. When the step runs on the
organization's server runner, the engine fills it in on every call:

```json
{
  "git_access": {
    "git_url":  "http://codeaf:8787/v1/factory/git/42/github.com/",
    "api_url":  "http://codeaf:8787/v1/factory/github/42",
    "username": "x-access-token",
    "password": "cfg_…",
    "repo":     "acme/api"
  }
}
```

- `git_url` stands in for `https://github.com/`.
- `api_url` stands in for `https://api.github.com`.
- `password` is the job's own git access (`cfg_…`), minted with the step's
  grant beside its model access (`cfj_…`, sent in `model_access`). It is not
  a GitHub token and makes no model call; the model access opens no door. It
  opens this one job's doors only, and stops working when the step's grant
  ends or the server runner no longer holds the job.
- `repo` is the job's repository, the only one the doors open.

The field is absent when the step does not run on the server runner, for
example on a person's own runner or a solo factory. The reasoner then works
as it does today.

## What the reasoner must do when `git_access` is present

1. **Git.** Run every git command for the job with these settings in the
   environment, never on the command line:

   ```
   GIT_CONFIG_COUNT=2
   GIT_CONFIG_KEY_0=url.<git_url>.insteadOf
   GIT_CONFIG_VALUE_0=https://github.com/
   GIT_CONFIG_KEY_1=http.<git_url without "github.com/">.extraheader
   GIT_CONFIG_VALUE_1=AUTHORIZATION: basic <base64("x-access-token:" + password)>
   ```

   Clone and set remotes with the ordinary `https://github.com/<repo>.git`
   address; the rewrite sends the request through the door. Do not write the
   password to the clone's `.git/config`, a credential helper's store or any
   file.
2. **GitHub API.** Use `api_url` as the API base, with
   `Authorization: Bearer <password>`. The door allows `GET /user`, reading
   `repos/<repo>` and its pulls, issues, commits, actions, check-suites,
   check-runs, statuses, contents, branches, collaborators, rules and compare,
   and writing (POST, PATCH, PUT) only under `repos/<repo>/pulls` and
   `repos/<repo>/issues`. It refuses other repositories, DELETE and every
   other write (settings, collaborators, hooks, keys, transfer). `POST graphql`
   opens only the four operations the runner sends (marking a pull request
   ready, resolving a review thread, reading a pull request's review threads
   and paging a thread's comments), matched word for word with exactly their
   variables, and only for the job's repository: by `owner`/`repo` for review
   threads, and for a node id after the door asks GitHub the node's kind and
   repository. Any other query or mutation is refused; a call that needs other
   GraphQL must use REST, or be left out on this path.
3. **No shared token.** Do not read `GH_TOKEN`, `GITHUB_TOKEN` or `gh auth`
   for the job while `git_access` is present, and do not fall back to them
   when a door refuses. A refusal is the job's answer: the member has no
   access, or the job is not held any more.
4. **gh CLI.** If the reasoner shells out to `gh`, replace those calls with
   REST calls to `api_url`. `gh` cannot be pointed at a plain-HTTP API base
   for github.com, so it would fall back to a shared token.
5. **Time limit.** A fetch or clone through the git door is given up after 15 minutes,
   the same limit as a direct clone.

## What the server reads for a member

The server's own reads for a member's job follow the same rule as the doors.
A request a member makes of the organization's server carries that member's
GitHub access, read once and only when a GitHub read needs it. The pipeline
file read at create and start, the start's recheck of the job's issue, Sync,
and a job's code owners all use it; each member's access keeps its own cache,
so one member's read never answers another's. A member with none gets a 409
with reason `github_access` and the sentence "Add your GitHub access to start
jobs on owner/name.", and GitHub is not asked. A read the server runner makes
for a job it holds is made as the job's starter. Reads with no member's
request in hand (the queue's recipe column) ask GitHub nothing: they show the
last member read, else the built-in steps.

The server's own grant stays on the organization's own work only: the poll
and intake of watched repositories, rule-started jobs, the repository list,
the GitHub status line and the author-access lookup on watched items.

## What the operator sees

Each door call appears in `GET /v1/factory/git-audit` with `by: "job"`,
next to the runner's own calls (`by: "runner"`). Once both nodes declare
`git_access`, the stack's `GH_TOKEN` can be removed from the `swe-af` and
`pr-af` services.
