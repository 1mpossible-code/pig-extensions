# Local PiG Go extensions

Live checkout: `~/.pig/agent/go-extensions`. PiG tracks each package by its local
path in `~/.pig/agent/settings.json`. Only source, fixtures, and docs belong here;
never copy settings, credentials, or sessions into this repo. Keep the upstream
notices in `cursor-provider/` and `pigpen-websearch/`, including the port fixtures.

## Checks and upgrades

Run `make check` from this directory. It uses the pinned Go modules and then
asks the installed PiG to build and register all five packages against its own
SDK. It needs no provider credentials or model requests; the first run may
fetch Go modules. Override the binary with `make check PIG=/path/to/pig`.

1. Back up the live checkout and `~/.pig/agent/settings.json`; note the current
   target of `/opt/homebrew/bin/pig`. Do not overwrite or copy auth or sessions.
2. Get the matching plain `pig` archive and `SHA256SUMS` from the [PiG releases](https://github.com/Pi-in-Go/PiG/releases).
   Verify the archive checksum before extracting. Keep the previous binary.
3. In each Go module, update `github.com/MichaelKinsy/PiG/extensions/sdk` to the
   candidate release's matching SDK tag and run `go mod tidy`. Review changes
   to `go.mod` and `go.sum`; run `make check PIG=/path/to/candidate/pig` before
   changing the symlink. Treat SDK errors as blockers, not reasons to bypass
   validation. Restart PiG and try a disposable coding task after switching.
4. Put the verified binary at `~/.pig/bin/pig-<version>` and switch the
   `/opt/homebrew/bin/pig` symlink. Fish and Workmux already invoke `pig`;
   neither needs reconfiguration. This is manually installed: use the release
   archive procedure again rather than relying on `pig update` or npm.

## Provider limits

- [Cursor CLI](https://cursor.com/docs/cli/reference/parameters): the installed
  CLI (`2026.12.10-bbb5732`) accepts stdin in `--print` mode when no positional
  prompt is passed. This was tested directly; it is not listed in CLI help.
  PiG sends the full serialized transcript without an argv or file handoff.
  After upgrading Cursor, verify a piped prompt in a trusted workspace. Model
  context limits still apply. Cursor stays in sandboxed ask mode: use a
  tool-capable PiG provider for native edits and test commands.
- [Codex CLI JSONL](https://developers.openai.com/codex/noninteractive): search
  requires structured sources, not URLs scraped from the model's summary.
  Unknown events are skipped; quota and failed turns report bounded errors.
  Codex is selected outside the repo in `~/.pig/agent/web-search.json`.

## Rollback

Switch `/opt/homebrew/bin/pig` back to its previous target and restore the last
known-good source revision and module files. Restore settings only if they
changed. Restart PiG; leave credentials, sessions, and `pig-agy` alone.

The initial laptop backup is `~/.pig/backup-maintainability.e8zGN4Te/`:
`go-extensions.tar` has the original source, `settings.json` has the prior
configuration, and `pig-link.txt` records the former npm-backed binary target.
