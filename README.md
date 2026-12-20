# flmnt

The developer CLI for the [flmnt](https://flmnt.dev) event-stream memory platform — authentication, workspace management, the connections a host grants on its own machine, and the setup that points MCP clients at a live flmnt.

## Install

### Shell (macOS / Linux)

```sh
curl -fsSL https://raw.githubusercontent.com/mmmnt/flmnt-cli/main/install.sh | sh
```

### PowerShell (Windows)

```powershell
irm https://raw.githubusercontent.com/mmmnt/flmnt-cli/main/install.ps1 | iex
```

### Homebrew

```sh
brew install mmmnt/tap/flmnt
```

### Scoop

```sh
scoop bucket add flmnt https://github.com/mmmnt/scoop-bucket
scoop install flmnt
```

### npm

```sh
npm install -g @mmmnt/flmnt --allow-scripts=@mmmnt/flmnt
```

The package downloads the binary in its install script, which npm 12 and later block unless the package is allowed;
`--allow-scripts` allows it (npm 11 and earlier run it either way).

### Go

```sh
go install github.com/mmmnt/flmnt-cli/v2@latest
```

### Binaries

Prebuilt binaries for macOS, Linux, and Windows (amd64/arm64) are attached to each [release](https://github.com/mmmnt/flmnt-cli/releases).

## Quickstart

Authenticate, pick a workspace, and wire Claude Code to your flmnt MCP:

```sh
flmnt login                                        # OAuth2 — browser PKCE (or --device for headless)
flmnt setup --server-url <flmnt-url> --project <name>   # wire this repo to a workspace
```

`--project` names the workspace **this repo** records into, by name — you do not need its id.
It is required, and it is the whole point: without it a repo falls back to the machine-wide
active workspace, so whichever workspace you last ran `flmnt workspace use` on decides where
every repo's sessions are written. One project's prompts and recaps land in another project's
stream, and `flmnt brief` opens sessions with the wrong project's state.

Once set, the repo is pinned: every hook targets that workspace regardless of what the CLI is
pointed at elsewhere. Setup prints which workspace it chose.

`flmnt setup` writes a project-local `.mcp.json` entry for the flmnt MCP plus the hook map in
`.claude/settings.local.json`. Its SessionStart hook, `flmnt session-start`, makes sure the session's
keyframe stream `{project}::{session_id}::keyframe` exists and tells the agent that stream_id, so no
CLAUDE.md or AGENTS.md text is needed for it; its UserPromptSubmit hook, `flmnt gate`, reads the same
stream. Hooks setup did not write stay as they were, and `setup` is idempotent.

`flmnt workspace use <name|id>` sets the ACTIVE workspace, which is a per-machine convenience
for ad-hoc commands — it does not decide where a configured repo records.

### Local flmnt (the compose harness)

A checkout can run against a local flmnt instead of the hosted one. **The CLI holds one login at a
time, and the login decides which.** `flmnt login` records a hosted session (the server it signed in
to, who the token says you are, the OAuth endpoints); `flmnt login --local` records a local session
(the loopback server, the derived sub). Either login replaces the other's session entirely — every
stored token for every server goes — and `flmnt logout` ends the session the same way: the config,
every token, the file keyring of older builds. **The local identity is not a login and stays.** It is
who this machine is (the derived `local_` sub); `flmnt login --local` records it once and reuses it
ever after, a hosted login keeps it (a person signed in to the cloud still pushes and links their
local records as it), and no logout removes it. `whoami` answers by the session's kind, never by which
credential happens to exist. Every command takes its upstream from the session, so a logged-in person
never passes `--server-url`; the chain is `--server-url` / `FLMNT_SERVER_URL` / **the login** /
`.flmnt.json` (the repo answers only when nothing is logged in). A loopback host —
`http://localhost:8000/mcp` — is local, anything else is hosted. The hosted path is unchanged:
credentials come from the keychain `flmnt login` filled.

**Identity.** A local flmnt mints credentials for a declared person, never for a default:

```sh
flmnt login --local                           # once per machine and OS user — no input; records the identity and obtains the harness token
flmnt local approve <code>                    # approve a client's pending sign-in (claude.ai, Claude Code) for the local login
flmnt login --local --new                     # mint a new local identity (new salt, new sub); the old sub stays in the history
flmnt whoami --json --client flmnt-cli        # the identity as one JSON object, with the client id derived for a tool
flmnt logout --local                          # end a local session (the identity stays)
```

`login --local` reads an identifying marker the machine already carries (macOS `IOPlatformUUID`,
Linux `/etc/machine-id`, Windows `MachineGuid`) and the OS user, and derives, deterministically:
`sub = "local_" + UUIDv5(c0a3f0d2-5b1e-4d7a-9c3e-2f6b8a1d4e70, marker + "\n" + osUser)` and
`client_id = "local_" + UUIDv5(sub's UUID, <tool name>)`. The same machine and user give the same sub
forever, a tool name the same client id forever, and two people or two machines never collide; the
`local_` prefix lets the hosted side recognise a local identity without a lookup. A new identity also
carries a random salt in the derivation (`marker + "\n" + osUser + "\n" + salt`), so no two logins
ever collide — not two people on cloned machine ids, not two logins of one person (QRM-ADR-016 §5g);
identities recorded before the salt keep their sub. Only the digest is kept, in the OS keychain under
its own service `flmnt-identity` (never the tokens' `flmnt-tokens`, which a logout sweeps; a build before 2.4.1 kept tokens under `quorum-cli`, and they are moved on first use), with
`~/.flmnt/local-identity.json` (0600) as a cache of it holding `{sub, created_at, salt?, history?}`,
never the marker. `flmnt login --local --new` mints a new identity on purpose — after a refused
connection on a teammate's harness, or for a fresh start — and keeps the old sub in the identity's
history, which `whoami` shows (`formerly local_…`) and which the link request will carry, so nobody
is ever asked which UUID was theirs. A machine with no readable marker is refused; nothing is
generated at random and nothing is reused from the hosted login. `login --local` takes the loopback
server from `--server-url` / `FLMNT_SERVER_URL` when one is named (a hosted URL is refused), else
`http://localhost:8000`, and records it as the session's server. `whoami --json` prints one object
`{"sub","workspace","client_id"?}`: from the local login when that is the session, from the stored
OAuth login when a hosted one is (`client_id` is then the registered OAuth client); `client_id` only
appears with `--client`. Not logged in (either kind): nothing on stdout, one reason line on stderr, exit 1. Plain
`whoami` says `local identity <sub>` for the local login.

**Signing a client in.** The local harness runs the real OAuth broker. A client that signs in to it
(claude.ai, Claude Code) is shown a code such as `BCDF-GHJK` and the command
`flmnt local approve BCDF-GHJK`. The command asks the broker's admin listener — a loopback-only port
(default `http://127.0.0.1:4012`, `--admin-url`) the edge never routes, so reaching it is the proof
that this is the machine — what the code is waiting for, shows it (`Approve Claude
(https://claude.ai/api/mcp/auth_callback) for sub local_…? [y/N]`; `--yes` answers), and approves it
for the local login: the sub, and the client id derived for the client's registered name (its client
id when it has no name), so that client's writes are attributed to it. A device code (the CLI's own
sign-in) is approved for the client id derived for `flmnt-cli`. No local login refuses before anything
is asked; the broker's refusals (`LOCAL_APPROVAL_UNKNOWN`, `LOCAL_APPROVAL_EXPIRED`,
`LOCAL_APPROVAL_ALREADY_APPROVED`, `LOCAL_SUB_INVALID`, `LOCAL_CLIENT_INVALID`,
`LOCAL_ADMIN_NOT_LOOPBACK`) are surfaced verbatim.

`flmnt login --local` also obtains the CLI's own harness token once the login is recorded: when the
session's server advertises a device grant in its OAuth discovery, the CLI runs the device grant as
`flmnt-cli` and approves its own user code over the admin listener (`--admin-url`) — nobody is sent to
a browser — then stores the token under that server URL as any login does and records the OAuth
endpoints in the session. Otherwise the login is recorded as before and the token step says it was
skipped and why.

**Converging on your cloud account (QRM-ADR-016).** Nothing is ever rewritten on a record: what you
wrote under your local identity keeps that author forever, in both stores. `flmnt sync push` carries
the identity this machine holds (and the subs it replaced) as `identity`, and the hosted side LINKS
them to the account you are logged in to in its join table before the records land, so wherever it has
to act on a local author — a question, a notification, an erasure — it resolves the person at that
moment. A teammate's `local_` records persist as written and you become their default target until
they link. The push needs both: the hosted login (`flmnt login`) and the identity (`flmnt login --local`,
kept through logins and logouts); when a hosted login has swept the local token, it is minted again
from the identity on the spot (`--admin-url`). One hosted account
per identity, ever: a sub another account holds is refused (`LINK_SUB_TAKEN`). `flmnt sync pull`
writes the cloud copy exactly as it is; a record that exists in both places with different content or
author is shown as a diff of the fields that differ and you answer `l` (keep yours) or `c` (take the
cloud's) — or `--take local|cloud` for all, which a script needs, since no answer stops the pull before
anything is written. A record you keep is marked in `~/.flmnt/sync-marks.json` and your next push
replaces its cloud copy (`replace`, admitted for records of your own identities); the mark is then
cleared. Counts are printed per stream: appended, skipped, overwritten, kept, replaced.

**Credentials.** Every command — `brief`, `gate`, `derive`, `record-*`, `workspace`, `sync`'s local
side and the connection verbs — authenticates from the keychain token stored under the server URL it
resolves: the one `flmnt login` stores for a hosted flmnt, the one `flmnt login --local` stores for the
harness, whose router and MCP require it. There is no other source: a server with no stored token is
refused as ``not logged in to <server>: run `flmnt login --local --server-url <server>` `` (or `flmnt
login` for a hosted one), nothing is substituted, and `flmnt health` reports the local identity and
the local token there — who it is for, or that same refusal. The `.mcp.json` entry `flmnt setup` writes is
url-only in both environments: `{"type":"http","url":"<server>"}`, no headers. When an endpoint
answers HTTP 401 or 403, `gate`, `session-start`, `derive --hook` and `corpus --hook` still say
`FLMNT_NOT_CONNECTED` on stderr and exit 0, naming the endpoint and the status, with the hint to sign
in again (`flmnt login --local` on loopback, where the refusal means the harness token is stale;
`flmnt login` off it) instead of the `local_graphql_endpoint` hint every other wrong answer carries.

### Connections on this machine (the host)

The host invites people into one workspace and manages their connections from the CLI, through
flmnt's door: core's GraphQL subgraph behind the router on this machine (`127.0.0.1:4000`). These
verbs reach it on loopback only, send the harness token `flmnt login --local` stored for the session's
loopback server (never a hosted login's), and take `--graphql-endpoint` when the
router is elsewhere on this machine (else `.flmnt.json`'s `local_graphql_endpoint`, else
`http://127.0.0.1:4000/graphql`).

```sh
flmnt connection invite --workspace <name or id> [--role read|write]   # mint a code for one person (read when no role is given); the code is shown once
flmnt connection list                                                  # who is connected: one block per person, one row per tool
flmnt connection role <sub | invite id | connection id> read|write    # change a person's role
flmnt connection delete <sub | invite id> [--client <client id>]      # end the person (their code and every connection), or with --client one tool
flmnt connection tunnel on|off                                         # declare or withdraw this machine's tunnel, so an invited guest can connect through it
flmnt local parity [--workspace <name or id>]                         # the parity of the workspace's latest finished rebuild
flmnt local progress [--workspace <name or id>]                       # how many entries that rebuild replayed
flmnt local rebuild [--workspace <name or id>]                        # rebuild the workspace's projections and wait for the outcome
flmnt export <path> [--workspace <name or id>]                         # export every workspace, or the one named, to an archive and wait for the outcome
flmnt import <path> [--as <name>]                                      # import an archive and wait for the outcome
```

A person is named by their sub and a tool by its client id, exactly what `flmnt whoami` prints on
their machine; the invite id and connection id the list prints are accepted too. `--workspace` is
resolved by name or id; `local parity` and `local progress` default to `.flmnt.json`'s `project_id`,
then the active workspace. `local rebuild` defaults to `project_id`, prints the run id, then waits for the
run's outcome (its replayed count and parity) and exits 0; a refusal (`RUN_OPEN`, `WRITES_PAUSED`,
`WORKSPACE_NOT_FOUND`) or an absent outcome exits 1, and Ctrl-C exits 130 with the run still going.
`export` and `import` wait the same way. A bare `<path>` is a file name in the node's exports folder;
after an export, any other path receives the archive, moved out of the folder at mode 0600; before an
import, any other path is copied into the folder at mode 0600 (refused when that name is taken). The folder printed is the one the running core binds; when the
checkout declares another, the CLI says so, and the declared one takes effect at the next `local up`.
There is no `--no-wait`. An invite sends one idempotency key per invocation and reuses it if the CLI
must send again, so an invite that already landed prints "already issued" and no code. `connection
delete` asks first on a terminal; `--yes` skips the question, and without a terminal it is refused
unless `--yes` is given. `connection tunnel on` tells flmnt a tunnel (such as ngrok) now reaches this
machine, so an invited guest's `flmnt setup` is admitted; it changes no file, and flmnt opens or closes
nothing on the network itself. `off` withdraws it, and a guest's setup is refused `TUNNEL_NOT_DECLARED`
until it is declared again. Every verb takes `--json` for the door's answer as it is.

An answer prints on stdout and exits 0; a read that finds nothing prints its detail and exits 0 too,
since an absence is data. A refusal prints on stderr and exits 1, as the door sent it:

```
WORKSPACE_NOT_FOUND: no live workspace is named lab book
remedy: name a live workspace
```

With `--json` a refusal is its extensions object (`code`, `detail`, `remedy`, `status`, `context`,
`details`), still on stderr. When nothing answers, the verbs say `FLMNT_NOT_CONNECTED` and exit 1.

### Connecting to another person's flmnt (the guest)

```sh
flmnt connect --server-url <the host's url> --code <code>
```

`connect` records the host's url and the code they gave you in `~/.flmnt/connections.json`, mode
0600, for `flmnt setup` to open the connection with. It sends nothing; a machine with no local
identity is refused `LOCAL_IDENTITY_REQUIRED` first (run `flmnt login --local`). A guest's `setup`
reaching the host through its url is not available yet: until it is, the recorded code waits.

A local server has no OAuth discovery to advertise its router. On a loopback server the CLI uses
where the composition publishes it, `http://127.0.0.1:4000/graphql`, so a directory with no `.flmnt.json`
(a new project, before `flmnt setup`) still reaches it. A checkout whose router is elsewhere declares it in
`.flmnt.json` as `"local_graphql_endpoint"`, which is read first (`--graphql-endpoint` /
`FILAMENT_GRAPHQL_ENDPOINT` still win), and `flmnt setup` preserves the field. `flmnt setup` always rewrites the `flmnt` entry of
`.mcp.json` to what it is asked for (other servers stay as they are); `pnpm env:local` in the checkout
restores the local entry.

### Running the local node

`flmnt local up` runs one node per machine, and that node holds every workspace. The stack is flmnt's
baseline harness (`~/.flmnt/harness/compose.yaml`, when present) with the checkout's own compose files
stacked on it in order (docker compose `-f`, the baseline first). Every store keeps its data on the host
under the node's volumes path, which the CLI passes to compose as `FLMNT_VOLUMES`. A checkout declares
all of this in `.flmnt.json`:

```json
{
  "project_id": "<workspace id>",
  "volumes_path": "~/.flmnt/volumes",
  "exports_path": "~/.flmnt/exports",
  "compose_files": ["docker/docker-compose.local.yml"],
  "env_file": ".env.local"
}
```

`volumes_path` defaults to `~/.flmnt/volumes`. `exports_path`, the folder the node writes archives to, defaults to
`~/.flmnt/exports`: `local up` makes it at mode 0700 with a `.gitignore` (written once, never
overwritten), hands it to compose as `FLMNT_EXPORTS_PATH` for core's bind, and refuses an exports folder and volumes
path that overlap. A relative `exports_path` is read against the directory holding `.flmnt.json`. The CLI keeps everything else it holds for a person under
`~/.flmnt` too, and moves in whatever an older build left in `~/.filament`.

The node's secrets are minted once into the OS keychain and handed only to the `docker compose` process,
as `FLMNT_SECRET_` variables, on every local command. They are each store's password, the harness CA, each
store's TLS key, and the workflow engine's: its database's password (`FLMNT_SECRET_WORKFLOW_DB`), the TLS
keys of the database's and the engine's certificates (`FLMNT_SECRET_WORKFLOW_DB_TLS_KEY`,
`FLMNT_SECRET_WORKFLOW_TLS_KEY`) and the key of core's client certificate for the engine
(`FLMNT_SECRET_WORKFLOW_CLIENT_KEY`). No key is written to a file. Only the public certificates are written,
under `certs/` in the volumes path: `ca.crt`, `<service>/node.crt` for each store, `flmnt-workflow-db` and
`flmnt-workflow`, and `flmnt-workflow-client/node.crt` (CN `flmnt-core`). The workflow database keeps its
data in `workflow-db/data`, which the CLI makes at mode 0700. flmnt's own services, the database and the
secrets holder run as your own uid and gid (`FLMNT_UID`, `FLMNT_GID`) unless the environment declares them.

The baseline needs Docker Engine 28 or later: the workflow engine's health check mounts an image. `local up`
refuses an older daemon before anything runs. `flmnt local status` shows each service's health check, the
engine's included, and on a local server `flmnt health` reports the engine as `workflow` when its container
is on this machine.

### Which workspace a command uses

`brief`, `derive`, `gate` and `record-*` resolve the project in this order, first match wins:

1. an explicit `--project <name|id>` on the command
2. `project_id` in the repo's `.flmnt.json` — written by `flmnt setup --project` (a repo still holding
   the former `.quorum.json` alone is read from it, and `flmnt whoami` says to rename it)
3. the active workspace (`flmnt workspace use`)

Step 3 is the fallback of last resort, not the norm. A repo that reaches it has no identity of its
own, so a per-machine setting decides where its memory goes — which is why `setup` now refuses to
configure a repo without naming a workspace.

### Environment variables

| Variable | What it sets |
|---|---|
| `FLMNT_SERVER_URL` | the flmnt server every command talks to, after `--server-url` and before the login |
| `FLMNT_PROJECT_ID` | the workspace `gate` and the PreCompact nudge use when nothing else names one |
| `FLMNT_CLIENT_ID` | the OAuth client id, after `--client-id` |
| `FLMNT_TOKEN_URL` | the OAuth token endpoint, after `--token-url` |
| `FLMNT_DEVICE_URL` | the device-authorization endpoint `flmnt login` uses |
| `FLMNT_DASHBOARD_URL` | the dashboard `flmnt dashboard` opens |
| `FLMNT_PROXY_PORT` | adds the older host-port proxy probe to `flmnt health` |

Each was named `QUORUM_*` before the product was flmnt (`QUORUM_SERVER_URL` and so on). The former name is
still read when the `FLMNT_*` one is unset, so an existing script keeps working; when both are set,
`FLMNT_*` wins.

## Commands

```sh
flmnt help                       # list all commands
flmnt <command> -h               # detailed help for a command

# Authentication
flmnt login                      # authenticate via OAuth2 (browser PKCE, or --device for headless); becomes THE login
flmnt login --local              # record the local login (derived from this machine + OS user); becomes THE login
                                 # and obtains the CLI's own token from the local server (--admin-url, default http://127.0.0.1:4012)
flmnt logout                     # sign out: clear the session and every stored token; the local identity stays
flmnt logout --local             # end only a local session
flmnt whoami                     # show your identity (from the login; no --server-url needed) and which workspace is in force here
flmnt whoami --json [--client <tool>]   # the identity as one JSON object (exit 1 when not logged in)

# Local harness
flmnt local up                   # start the local node: the baseline harness + the checkout's compose_files, stores under volumes_path
flmnt local down                 # stop it; every store's data stays under the volumes path
flmnt local status               # list its services, each with its health check's state, then the exports folder core binds
flmnt local compose <args...>    # any other docker compose call on the same stack (a seed job, a restart, logs)
flmnt local parity [--workspace <name|id>]     # the parity of the workspace's latest finished rebuild
flmnt local progress [--workspace <name|id>]   # how many entries that rebuild replayed
flmnt local rebuild [--workspace <name|id>]    # rebuild its projections: prints the run id, then waits for the outcome (Ctrl-C leaves the run going, exit 130)
flmnt export <path> [--workspace <name|id>]    # write an archive into the exports folder (another path: moved out to it at 0600) and print its full path
flmnt import <path> [--as <name>]              # read an archive from the exports folder (another path: copied in at 0600 first)
flmnt local approve <code> [--yes] [--admin-url <url>]   # approve a client's pending sign-in on the local broker for the local login

# Connections (the host, on this machine)
flmnt connection invite --workspace <name|id> [--role read|write]   # mint a one-time code for one person
flmnt connection list                                               # who is connected, by person and tool
flmnt connection role <handle> read|write                           # change a person's role
flmnt connection delete <handle> [--client <id>] [--yes]            # end a person, or one tool
flmnt connection tunnel on|off                                      # declare or withdraw this machine's tunnel
flmnt connect --server-url <url> --code <code>                      # the guest: record a host and its code for setup

# Workspaces
flmnt workspace list             # list workspaces you own or are a member of
flmnt workspace create <name>    # create a workspace and make it active
flmnt workspace use <name|id>    # set the active workspace
flmnt workspace rename <name|id> <new-name>       # rename a workspace you own
flmnt workspace delete <name|id> --yes            # delete a workspace you own (refuses without --yes); on this machine it waits for the deletion to finish (Ctrl-C leaves it going, exit 130)
flmnt workspace members <name|id>                 # list members of a workspace
flmnt workspace add-member <name|id> @username    # add a member to a workspace you own
flmnt workspace remove-member <name|id> @username # remove a member from a workspace you own

# MCP / Claude Code integration
flmnt setup --server-url <url> --project <name|id>
                                 # install the automation kit: .mcp.json + full lifecycle hook map
                                 # + .claude/commands/flmnt-* slash commands + tool permissions (idempotent)
                                 # --project is REQUIRED and pins THIS repo to that workspace
flmnt proxy                      # run the local MCP proxy (injects Authorization: Bearer)

# Data
flmnt sync push                  # sync local data up to the remote workspace as your cloud account; your local identity is linked to it, records keep their author
flmnt sync pull [--take local|cloud]   # sync remote data down to local; each record that differs in both places is a diff you decide
                                 # the local side authenticates with the harness token `flmnt login --local` stored

# Memory (continuity loop + deterministic writes for hooks / CI)
flmnt session-start              # SessionStart: make sure {project}::{session}::keyframe exists (session_id from the hook JSON on stdin) and print the stream_id to pass to write_keyframe/read_keyframe; FLMNT_NOT_CONNECTED on stderr, exit 0, when no flmnt answers or its endpoint answers with an error
flmnt brief                      # SessionStart: inject latest keyframe + recent decisions + directions/questions + mistakes
flmnt derive --hook              # Stop: derive prompts/keyframes/mistakes from transcript + git (FLMNT_NOT_CONNECTED on stderr when no flmnt answers or its endpoint answers with an error)
flmnt derive --intent            # how captured prompts classify, and the openers the lexicon missed
flmnt record-metric --name <n> --value <v>   # write an operational metric to {project}::metrics
flmnt record-metric --hook       # PostToolUse: emit a CI metric for the command that just ran (stdin)
flmnt record-plan --content <p>  # write a multi-step plan to {project}::plan
flmnt record-supersession --content <c> --supersedes <id>  # replace a decision (SUPERSEDED_BY edge)
flmnt record-attestation --kind <k> --note <n>             # ContextAttestation metric

# Doctrine as markdown (generated — never hand-maintained)
flmnt corpus                     # render the workspace's DOC-NODE documents from its domain stream into ~/.flmnt/corpus/<workspace id> (0700)
flmnt corpus --out training       # …into a folder you name instead
flmnt corpus --project platform --out training   # …from another workspace you can reach
flmnt corpus --hook --project platform            # SessionStart: refresh silently into ~/.flmnt/corpus/<workspace id>, never fail a start (FLMNT_NOT_CONNECTED on stderr when no flmnt answers or its endpoint answers with an error)

# Utilities
printf 'client=flmnt-app\nlevel=node\n' | flmnt token | app   # git-credential style: a 60-second connection token for the flmnt app (client=flmnt-app; workspace=<id> or level=node), `token=<t>` on stdout; refuses a terminal on stdout, never prints the host credential, takes no flags
flmnt health                     # probe the configured server's /health (local or hosted) and, locally, the local identity
flmnt gate                       # UserPromptSubmit hook: keyframe-recency check on {project}::{session}::keyframe, session_id from the hook JSON on stdin; FLMNT_NOT_CONNECTED on stderr, exit 0, when no flmnt answers or its endpoint answers with an error
flmnt dashboard                  # open the dashboard in a browser
flmnt version                    # print the version
```

## License

[Apache-2.0](./LICENSE). The flmnt CLI is open source; the flmnt platform is proprietary.
