# ketchup-plan — the CLI works against the local harness without losing the hosted path

Founder directive: "catch the CLI up with the recent changes ... make sure the CLI work doesn't remove
remote functionality, we need to extend local support. I think the CLI has some of that work already
that can be extended."

Contract (quorum repo, 2026-10-19): `scripts/env.sh` resolves `local | localstack | aws`;
`scripts/flmnt-cli.sh` runs the hooks' CLI with `QUORUM_SERVER_URL=http://localhost:8000/mcp` in
`local`; `scripts/mcp-auth-header.sh` (the `.mcp.json` headersHelper) prints
`{"Authorization":"Bearer <offline-minted RS256>","X-Workspace-Id":"<workspace>"}` in `local` and
delegates to `flmnt mcp auth-header` in `aws`. The harness publishes ONLY `127.0.0.1:8000` (the MCP).

What the CLI already had: `sync`'s local side runs a headers-helper (`runAuthHelper`) gated on a
`.quorum.json`. Every other command authenticated from the keychain only, so against the harness it
went quiet. The helper path becomes the shared local-credential path; the keychain/OAuth path is
untouched and stays first for a non-loopback server.

Identity contract (founder-ruled, revised final + addendum, 2026-10-19 — replaces every earlier
note): the CLI owns a LOCAL LOGIN and the quorum helper only consumes it. `flmnt login --local` takes
no input: it reads the host marker (macOS IOPlatformUUID / Linux machine-id / Windows MachineGuid)
and the OS user, derives sub = "local_" + UUIDv5(Namespace, marker + "\n" + osUser), prints it, and
writes ~/.filament/local-identity.json (0600) holding {sub, created_at} — never the marker; refuses
when no marker can be read. `flmnt logout --local` removes the file. client_id = "local_" +
UUIDv5(sub, tool). `flmnt whoami --json [--client <tool>]` prints {sub,workspace,client_id?}:
loopback → local login (absent → exit 1, "run flmnt login --local"), hosted → keychain (client_id =
the registered OAuth client). Plain whoami says "local identity <sub>". The CLI runs the helper with
`--client flmnt-cli` appended; no BROKER_CLIENT_ID. Fail closed; refusals surfaced verbatim.

## Bursts

- [x] Burst 1: `setup.HeadersHelper(dir)` reads the `flmnt` entry's headersHelper from `.mcp.json` [depends: none]
- [x] Burst 2: `isLoopback` names a loopback server URL (shared with `secureEndpoint`) [depends: none]
- [x] Burst 3: `health` probes the configured server's `/health`, names the environment it resolved, and probes core/engine/proxy only when CORE_URL / ENGINE_URL / QUORUM_PROXY_PORT are declared [depends: 2]
- [x] Burst 4: `setup` preserves a loopback `flmnt` entry … — REVERSED by founder ruling ("setup should override the flmnt key no matter what"): the entry is always rewritten; other servers verbatim [depends: 1,2]
- [x] Burst 5: `runAuthHelper` returns the helper's Authorization AND X-Workspace-Id, runs it with BROKER_CLIENT_ID=flmnt-cli, and carries its stderr line in the error [depends: none]
- [x] Burst 6: the helper command resolves flag → `.mcp.json` headersHelper → the project-gated default [depends: 1]
- [x] Burst 7: `bestEffortBearer` tries the helper first on a loopback server and second elsewhere; `--auth-cmd` is a root persistent flag; helper output is memoized per command [depends: 2,5,6]
- [x] Burst 8: `workspace` commands authenticate through the same bearer path [depends: 7]
- [x] Burst 9: `whoami --json [--client <tool>]` — local login on a loopback server, stored login elsewhere; built once against the keychain, removed on the hold, rebuilt on the final contract [depends: 15]
- [x] Burst 10: `whoami` on a loopback server decodes the helper's bearer instead of saying "Not logged in." [depends: 7]
- [x] Burst 11: on a loopback server the helper's workspace beats the machine-wide active workspace as the project fallback [depends: 7]
- [x] Burst 12: `sync --local-workspace` defaults to the helper's X-Workspace-Id, then the old "quorum" [depends: 5,6]
- [x] Burst 13: `health` on a loopback server reports the helper: the minted actor, or the helper's reason [depends: 3,7]
- [x] Burst 14: README documents the local path beside the remote one [depends: 1-13,15,16]
- [x] Burst 15: `internal/identity` — local_-prefixed UUIDv5 derivation under a fixed namespace, the host marker readers, the digest-only login file [depends: none]
- [x] Burst 16: `login --local` (no input) records the derived sub, `logout --local` removes it; refuses without a marker [depends: 15]
- [x] Burst 17: the helper runs with `--client flmnt-cli` (BROKER_CLIENT_ID dropped) [depends: 5]
- [x] Burst 18: on a loopback server the checkout's `local_graphql_endpoint` (.quorum.json) is the GraphQL endpoint before `<server>/graphql`; setup preserves the field; the `--client` strip is gone (the helper takes the last one) [depends: 2]

## Left open (founder decisions — not guessed)

- CLOSED (founder): the harness publishes the router at 127.0.0.1:4000 and the checkout declares it as
  `local_graphql_endpoint` in .quorum.json (burst 18).
- CLOSED (founder): setup overrides the `flmnt` key no matter what.
- CLOSED: the helper takes the LAST `--client`, so the CLI appends its own and parses nothing.
- CLOSED (founder): hosted `whoami --json --client` reports the registered OAuth client id as is.

## Bottle 5.3 — the helper retires (QRM-ADR-015 §1, §6)

quorum's `scripts/mcp-auth-header.sh` is gone and `.mcp.json` is url-only, local and hosted alike. The
CLI's harness credential is the keychain token `flmnt login --local` stores (Bottle 5.2), read exactly
as the hosted login's; nothing runs a helper any more.

- [x] Burst 19: `bestEffortBearer` reads the keychain only, for a loopback server too [depends: 7]
- [x] Burst 20: a server with no stored token is refused with the login that fills it — `flmnt login --local --server-url <server>` for the harness [depends: 19]
- [x] Burst 21: `sync`'s local side authenticates from the keychain; `--local-auth-cmd` goes; `--local-workspace` defaults to "quorum" [depends: 19,20]
- [x] Burst 22: `health` on a loopback server reports the stored local token (who it is for, or the refusal) instead of running the helper [depends: 20]
- [x] Burst 23: the project chain is the same on every server — flag, repo pin, active workspace; `helperWorkspace` goes [depends: 11]
- [x] Burst 24: `runAuthHelper`, `localCredentials`, `--auth-cmd`, `resolveAuthCmd`, `setup.FlmntEntry` removed [depends: 19-23]
- [x] Burst 25: the url-only `.mcp.json` entry is asserted for both environments; README/npm README no longer name a helper [depends: 24]

## Bottle 5.4 — identity and session are separate (founder rulings 2026-10-20; QRM-ADR-016 §5)

v1.13.0 made "one login at a time" delete the local identity on a hosted login and on logout; ADR-016
needs the identity AND a hosted token on the same machine at `sync push` and at the first team login.
The identity is who the machine is; the session is which upstream is active. whoami answers by the
session's kind — the v1.13.0 bug stays fixed by the kind, not by deleting the other credential.

- [x] Burst 26: merge v1.13.0; `login --local` records the session first, then obtains the harness token for the session's server [depends: none]
- [x] Burst 27: a hosted login replaces the session and keeps the local identity [depends: 26]
- [x] Burst 28: `logout` ends the session, clears every token, keeps the identity and says so; the real sweep leaves local-identity.json [depends: 26]
- [x] Burst 29: `logout --local` ends a local session only; a hosted session is left alone [depends: 28]
- [x] Burst 30: identity.Remove and the cmd seam go — nothing removes the identity [depends: 27,29]
- [x] Burst 31: whoami pinned: a hosted session answers hosted while the identity is present [depends: 27]
- [x] Burst 32: README / npm README / help texts [depends: 26-31]
- [ ] Burst 33 (ADR-016 §5, after the founder flips): the identity moves to the OS keychain under its OWN service (never "quorum-cli"; file backend outside ~/.filament/keyring) with a salt and an old→new history; `login --local --new` re-mints and records the relationship [depends: ruling]

## Bottle R — EXT-05's Phase 3 verbs against FLMNT-SPEC-SRV-005 (flmnt 3e46bc53, 19c1bf4f; CD-3 to CD-11)
The door is core's subgraph behind the loopback router (127.0.0.1:4000, FLMNT-SCAF-24); its SDL is
`crates/flmnt-core/src/features/subgraph/subgraph.graphql` on flmnt's `cqrs/integration`, vendored in
`internal/door/testdata`. Each verb sends one operation (with the harness token since Bottle S; CD-10 sent none), and reads a
mutation's `status` (CD-4), a read's answer or its `Absence` (CD-5), or a refusal's `errors[0].extensions`
whole. Rulings: coordinator 084f832d (CL-1, CL-3, CL-4, CL-5, CL-8, as recommended); founder 3e64d791
(CL-2 "remove them", CL-6 "needs to be built", CL-7 "wait until rank 79").
- [x] R1: `apiclient.Query` returns a `*Refusal` carrying code, detail, remedy, status, context and details; an error with no extensions code stays a plain error [depends: none]
- [x] R2: the door client (`internal/door`): loopback only, refused before any call; no Authorization header; every document registered [depends: R1]
- [x] R3: `--workspace <name or id>` resolves through `workspaceLookup`; WORKSPACE_NOT_FOUND passes through [depends: R2]
- [x] R4: `connection invite --workspace <w> [--role read|write]`: one idempotency key per invocation, reused when a send's outcome is unknown; 201 prints the code once, 200 prints "already issued" (CD-11) [depends: R3]
- [x] R5: `connection list` over `listConnections` [depends: R2]
- [x] R6: `connection role <handle> read|write [--workspace]` and `connection delete <handle> [--client <id>] [--workspace] [--yes]`; an invite id or connection id resolves through the list (CD-8); delete asks on a terminal, refuses without one unless --yes (CL-8) [depends: R5]
- [x] R7: `local parity` and `local progress [--workspace]`: the answer or the Absence (exit 0); default .flmnt.json project_id, then the active workspace, else refused (CL-5) [depends: R3]
- [x] R8: `flmnt connect --server-url <url> --code <code>`: no network call; LOCAL_IDENTITY_REQUIRED; `{server url, code}` at 0600 in ~/.flmnt/connections.json (CL-6) [depends: none]
- [x] R9: the contract proof: every document validates against the vendored SDL, and every exported operation is sent or named (openConnection, CD-3) (CL-1) [depends: R2]
- [x] R10: host `setup` resolves --project through workspaceLookup on a loopback --server-url; the url is unchanged (CL-7) [depends: R3]
- [x] R11: removed `link`, `local approve`, `local claim`, `mcp auth-header` and `login --local`'s device grant; no command sends a bearer to a loopback server (CL-2, CD-10) [depends: none]
- [x] R12: README, npm README and help text [depends: R4-R11]
- [x] R13: module path `/v2` for the major version; no release until the founder's word [depends: R11]
- [x] R14: one local end-to-end run against `cargo xtask integration composition` before the PR leaves draft (CL-1): flmnt b0a47d5, the tier green and the CLI driven through its router; it found two defects (an Absence's status typed int; /dev/null taken for a terminal), fixed in d3cf5a2 and 0d20f86 [depends: R1-R13]
- [ ] Not built in this bottle: a remote guest's `setup` reaching `openConnection` (CD-3, 1a7c6dbc: the MCP relay row comes after the freeze); host `setup`'s `?client=&workspace=` url (CL-7, rank 79); export, import and `connection tunnel` (EXT-05's later rows)

## Bottle S — the harness token and `local approve` return (founder 2026-11-28: f45a002b, 78e9695d)
Rulings: "bring the command back in, I don't want to go the harness route" (f45a002b) and "CLI sends
loopback token again" (78e9695d, superseding 67a5bec7's "Build harness change, then release"). They
partially reverse CL-2 and CD-10: the harness router (:4000) and MCP require the broker's bearer
(QRM-ADR-015, unchanged), so v2 ships against the harness as it is. v1's code (b7d2c0b^) is the source.
- [x] S1: `flmnt local approve <code> [--yes] [--admin-url]` and `internal/localadmin` return as v1 had them, refusals verbatim [depends: none]
- [x] S2: `login --local` records the identity (the derived `local_` sub, unchanged) and then runs the device grant as `flmnt-cli`, approving its own code over the admin listener, and stores the token under the session's server URL [depends: S1]
- [x] S3: `bestEffortBearer` sends the keychain token to a loopback server again, so the GraphQL client, `workspace` and `sync`'s local side (minted again from the identity when a hosted login swept it) carry it; `health` reports the token beside the identity [depends: S2]
- [x] S4: the door client is built with the token: the door verbs send the local login's token for the session's loopback server (`--server-url`), never a hosted login's; the SRV-005 contract tests are untouched [depends: S3]
- [x] S5: a loopback 401/403 says "sign in again with `flmnt login --local`" again (reverses #2's endpoint hint) [depends: S3]
- [x] S6: README, npm README, help text and this plan [depends: S1-S5]
- Still removed: `link`, `local claim`, `mcp auth-header` (R11).
