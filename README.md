# PiG native extensions

Source collection for five Go extensions for [PiG](https://github.com/Pi-in-Go/PiG). For day-to-day use, install the standalone packages you need. This repository is useful for reading, developing, or validating the extensions together; it is not a single installable package.

| Extension | What it changes in PiG |
|---|---|
| [Auto Session Name](https://github.com/1mpossible-code/pig-auto-session-name) | Names sessions that would otherwise stay unnamed. |
| [Cursor Provider](https://github.com/1mpossible-code/pig-cursor-provider) | Native alternative to `@netandreus/pi-cursor-provider`; uses the official Cursor CLI in read-only ask mode. |
| [Pigpen Websearch](https://github.com/1mpossible-code/pig-websearch) | Replaces overlapping web tools from `pi-web-access` or upstream Pigpen Websearch; not every upstream feature is ported. |
| [Safe Guard](https://github.com/1mpossible-code/pig-safe-guard) | Adds approval prompts to existing tools; not a sandbox. |
| [Workmux Status](https://github.com/1mpossible-code/pig-workmux-status) | Sends session status to Workmux in tmux; does not replace Workmux. |

[Compact Footer](https://github.com/1mpossible-code/pig-compact-footer) is a separate package that replaces the interactive PiG footer. It is not included in this checkout.

## Install an extension

Requires PiG and Go 1.26+. Pick an extension from the table above and follow its README for dependencies and limitations. For example:

```sh
pig install git:https://github.com/1mpossible-code/pig-auto-session-name.git
```

Restart PiG. Install either the standalone package or the matching local copy, not both, to avoid duplicate registrations. To uninstall a standalone package, use `pig remove` with the same Git URL.

## Work from this checkout

```sh
git clone https://github.com/1mpossible-code/pig-extensions.git
cd pig-extensions
pig install ./auto-session-name
```

Replace `./auto-session-name` with the extension directory you want. To check the collection without installing anything:

```sh
make check  # optional convenience target: runs Go tests and PiG validation
```

Without Make, validate the five packages directly:

```sh
pig install --validate-only --no-approve ./auto-session-name ./cursor-provider ./pigpen-websearch ./safe-guard ./workmux-status
```

The Cursor and web-search directories retain their upstream license notices, credits, and port fixtures. See each package’s README for provider requirements; no provider credentials are needed for validation.
