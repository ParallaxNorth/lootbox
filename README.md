# lootbox

`lootbox` is a standalone pentest environment and loot store with a modern
terminal UI. It keeps track of the values you constantly paste into commands
during an engagement:

| Variable | Managed value |
| --- | --- |
| `LB_IP` | Active host's IP address (unset if the host has none) |
| `LB_URL` | Active host's URL/domain (unset if the host has none) |
| `LB_USER` / `LB_PASS` | Active credential pair |
| `LHOST` / `LPORT` | Listening host and port for reverse shells |

Each value is stored in a JSON state file, and every change atomically
regenerates a small `env.sh` that you can source from your shell. `lootbox`
originated as part of [ParallaxNorth/relik](https://github.com/ParallaxNorth/relik)
and is now a standalone tool with no dependencies beyond a POSIX shell and a
terminal. It uses a portable JSON store and generated `env.sh` format.

## Features

- Modern, responsive TUI built with [Bubble Tea](https://github.com/charmbracelet/bubbletea)
  and [Lip Gloss](https://github.com/charmbracelet/lipgloss)
- Full CLI for scripting and dotfile/shell integration
- Hosts with an IP, URL, or both (plus one-click/IP+URL combining) and credentials with notes and active selections
- Multiple named lootbox collections (workspaces) with transparent Default behavior
- Passwords masked in the TUI and CLI by default, revealed on demand with `p` or `--reveal`
- Optional at-rest encryption with AES-256-GCM and a scrypt-derived passphrase key
- Safe password entry via terminal prompt or `--password-stdin` (no shell history)
- Input validation and output sanitization against terminal escape injection
- Atomic state writes; permissions tightened to `0600` files and private `0700` directories
- Quick **Deactivate** (clear active env vars, keep loot) and **NUKE** (shred everything)
- Safe POSIX shell quoting for generated exports
- Single static binary with no runtime dependencies
- Prebuilt Linux, macOS, and Windows releases (amd64 and arm64)
- `go install` support

## Installation

### Prebuilt binary (recommended)

Download the archive for your platform from the
[GitHub Releases](https://github.com/ParallaxNorth/lootbox/releases/latest) page.
Archives are named `lootbox_<version>_<os>_<arch>.tar.gz` (`zip` on Windows),
and `checksums.txt` is published alongside them.

For example, on Linux amd64:

```sh
VERSION=1.0.0
curl -LO "https://github.com/ParallaxNorth/lootbox/releases/download/v${VERSION}/lootbox_${VERSION}_linux_amd64.tar.gz"
tar -xzf "lootbox_${VERSION}_linux_amd64.tar.gz"
install -m 0755 lootbox ~/.local/bin/lootbox
lootbox --version
```

Make sure `~/.local/bin` (or wherever you install it) is on your `PATH`.

### With Go

Requires Go 1.24.2 or newer:

```sh
go install github.com/ParallaxNorth/lootbox@latest
```

The binary is installed into `$(go env GOPATH)/bin`.

### From source

```sh
git clone https://github.com/ParallaxNorth/lootbox.git
cd lootbox
go build -trimpath -o lootbox .
# or: make build   (writes dist/lootbox with version metadata)
```

## Quick start

```sh
# Launch the interactive TUI (also started by running `lootbox` with no args)
lootbox

# Or add entries from the CLI
lootbox host add 10.10.10.10 --note "initial host"
lootbox host add --url corp.local --note "web"
lootbox host add 10.10.10.25 --url web.corp.local
printf '%s\n' 's3cret!' | lootbox cred add alice --password-stdin --note "found in share"
lootbox lhost set 10.10.14.20
lootbox lport set 4444

# Load the active values into your current shell
eval "$(lootbox env)"
# or source the generated file:
# source "${XDG_DATA_HOME:-$HOME/.local/share}/lootbox/env.sh"

echo "$LB_IP"        # 10.10.10.10 (or unset if the active host has no IP)
echo "$LB_URL"       # corp.local  (or unset if the active host has no URL)
echo "$LB_USER"      # alice
```

### Automatic shell refresh

A child process cannot directly modify its parent shell's environment. To make
the current terminal refresh safely and automatically, add the shell
integration to your `~/.bashrc` or `~/.zshrc`:

```sh
eval "$(lootbox shell-init bash)"   # or: eval "$(lootbox shell-init zsh)"
```

This installs:

- a `lootbox` shell function that runs the real binary and then re-sources the
  generated env file, so switching hosts/lootboxes in the TUI (or via
  `lootbox workspace use`) refreshes your current terminal as soon as the
  command exits;
- a prompt hook that picks up changes made from other terminals;
- a safe fallback that `unset`s `LB_IP`, `LB_URL`, `LB_USER`, `LB_PASS`,
  `LHOST`, and `LPORT` (plus legacy `LB_TARGET`/`LB_DOMAIN`) when the env file
  has been removed/deactivated.

The env file is written atomically by `lootbox`, so sourcing it is safe. If you
change `LOOTBOX_STATE` or `LOOTBOX_ENV_FILE`, re-run the `shell-init` line (or
put it after those variables in your rc file). The integration is generated
from your current paths and does not create state files or prompt for
passphrases.

For a one-off manual refresh you can still run `eval "$(lootbox env)"` or
source the env file directly. `env.sh` unsets variables that are not active, so
it never clashes with standard shell variables such as `USER` or `PASSWORD`.

## TUI

Run `lootbox` or `lootbox tui`. Wide terminals get a sidebar with navigation
and the currently active environment; narrower terminals switch to a compact
tabbed layout. The minimum supported size is 60x20. The interface uses the
terminal's standard 16-color palette, so your terminal color theme is applied
automatically. Passwords are displayed as `••••••••` until you press `p`.

Focus is nested between the collection sidebar and the selected collection's
list:

1. **Collection sidebar (initial focus):** `↑`/`↓` or `k`/`j` selects a
   collection (Hosts, Credentials, Settings). Press `→`, `l`, or `Enter` to
   move focus into that collection's list.
2. **Collection list:** `↑`/`↓` or `k`/`j` moves between entries (or settings
   rows). Press `←`, `h`, or `Esc` to go back up to the collection sidebar.

The focused panel is outlined in the accent color, and the cursor highlight
only appears in the focused level.

| Key | Action |
| --- | --- |
| `↑`/`↓` or `k`/`j` | Select a collection (sidebar) or move within the list |
| `→` / `l` | Move focus from the collection sidebar into the list |
| `←` / `h` | Return focus from the list to the collection sidebar |
| `Enter` | Open the selected collection (sidebar) / make entry active or edit setting (list) |
| `Esc` | Return from the list to the collection sidebar |
| `Tab` / `Shift+Tab`, `1`–`4` | Switch collections (stay at the current focus level) |
| `a` | Add an entry to the selected collection (list focus) |
| `c` | Combine an IP-only host with a URL-only host (Hosts list focus) |
| `y` | Open the Copy popup for the selected entry's filled fields (list focus) |
| `e` | Edit note (or setting, list focus) |
| `x` / `d` | Delete entry / clear setting (confirmation required, list focus) |
| `u` | Unset active entry / clear setting (list focus) |
| `p` | Show or hide passwords (list focus) |
| `D` | **Deactivate** environment (confirmation required) |
| `N` | **NUKE** store and env file (type `NUKE` to confirm) |
| `?` | Help overlay |
| `q` / `Ctrl+C` | Quit |

Inside forms: `Tab` / `↑` / `↓` moves between fields, `Enter` advances to the
next field and submits on the last one, `Ctrl+S` saves from any field, and
`Esc` cancels. Confirmation prompts require `y`; `n` or `Esc` cancels.

**Deactivate (`D`)** clears the active host/credential and `LHOST`/`LPORT`,
removes the generated `env.sh`, and keeps all stored hosts and credentials.
**NUKE (`N`)** unsets everything, shreds and removes the env file and state
store, and permanently deletes all stored loot after you type `NUKE` to
confirm.

The **Settings** view also manages lootbox collections and encryption:

- **Lootbox** dropdown — shows the active lootbox (for example `Default`).
  Press `Enter` to open the selector, use `j`/`k` or `↑`/`↓` to choose
  `Default` or any created lootbox, and press `Enter` to activate it. Switching
  updates the generated env file to that lootbox's previously active values (or
  removes the env file if it had none active).
- **`[ Create new Lootbox ]`** — press `Enter`, type a name, and press `Enter`.
  The new lootbox is created with empty collections, becomes the primary
  lootbox immediately, and remains active in future sessions.
- **Encryption Status** indicator (`Not encrypted` or
  `Encrypted (AES-256-GCM)`) and **`[ Encrypt This Lootbox ]`** button. Select
  it with `Enter` to encrypt the active lootbox using either a passphrase
  entered in the dialog or a `0600` passphrase file path. When already
  encrypted, the status reflects that and the button reports it is already
  encrypted.

The **Default** lootbox uses the standard state file and workflow, so
single-lootbox users do not notice any difference. Each lootbox keeps its own
collections, active selections, encryption state, and `LHOST`/`LPORT`.

## CLI reference

```
lootbox [status|env|tui|host|cred|lhost|lport|workspace|shell-init|encrypt|decrypt|deactivate|nuke]
```

With no arguments, `lootbox` starts the TUI.

### Multiple lootboxes

```sh
lootbox workspace list          # alias: lootbox ws / lootbox lootboxes
lootbox workspace create "Client A"
lootbox workspace use "Default"
lootbox workspace use "Client A"
```

`workspace create` creates a new empty lootbox, makes it active, and loads it
for this and future sessions. `workspace use <name>` switches to another
lootbox by name or id (case-insensitive) and updates `env.sh` to that
lootbox's previously active values. With the `shell-init` integration installed,
your current terminal refreshes automatically after the command or TUI exits;
otherwise run `eval "$(lootbox env)"` or open a new shell.

### Hosts

A host has an IP address, a URL/domain, or both, plus an optional note.

```sh
lootbox host add <value> [--note TEXT] [--active]
lootbox host add [--ip IP] [--url URL] [--note TEXT] [--active]
lootbox host list
lootbox host use <id>
lootbox host note <id> [text...]
lootbox host rm <id>
lootbox host unset
lootbox host combine <ip-host-id> <url-host-id>
```

A positional value is classified automatically: a valid IP address goes into
the IP field, anything else goes into the URL field. You can combine a
positional value with the other field's flag:

```sh
lootbox host add 10.10.10.10 --note "initial host"        # IP only
lootbox host add --url corp.local --note "web"            # URL/domain only
lootbox host add 10.10.10.10 --url corp.local             # both
```

Selecting an IP-only host exports `LB_IP` and unsets `LB_URL`; selecting a
URL-only host exports `LB_URL` and unsets `LB_IP`; selecting a host with both
exports both.

`host combine` merges an IP-only host with a URL-only host into one host with
both fields. The IP-only host's id is retained, notes are joined, and an active
selection follows the merged host. In the TUI, highlight an incomplete host in
the Hosts list and press `c`, then choose the complementary host and press
`Enter`.

### Credentials

```sh
lootbox cred add <username> [--note TEXT] [--active]
lootbox cred list
lootbox cred use <id>
lootbox cred note <id> [text...]
lootbox cred rm <id>
lootbox cred unset
```

Credentials accept `-p` / `--password` / `--pass`, `--password-stdin`, or an
interactive hidden prompt if no password flag is given. Prefer the hidden
prompt or `--password-stdin`: flags are visible in shell history and process
listings.

```sh
lootbox cred add alice --note "share"                 # prompts without echo
printf '%s\n' 's3cret!' | lootbox cred add alice --password-stdin --note "share"
lootbox cred add guest --password ""                  # empty password (scripts)
lootbox cred add svc --password 'pw' --hash 'NTLM...' --domain CORP --note "AD service"
```

Credentials have `username`, `password`, `hash`, `domain`, and `note` fields;
hash and domain are optional. Hashes are masked like passwords in listings and
message output, and shown with `--reveal`.

Passwords are masked as `••••••••` in `status`, `cred list`, and command
messages by default. Use the global `--reveal` flag when you explicitly need
them in output (`lootbox status --reveal`, `lootbox cred list --reveal`).
`lootbox env` intentionally prints the real active values so shells can eval it.

Aliases:

- `host`: `hosts`
- `cred`: `c`, `creds`, `credentials`
- `list`: `ls`
- `rm`: `remove`, `delete`, `del`
- `unset`: `clear`, `none`
- `status`: `show`
- `lhost`: `lh`
- `lport`: `lp`

The first host/credential added to an empty collection becomes active
automatically; adding more entries leaves the active selection unchanged
unless `--active` is used. Deleting the active entry clears the active
selection.

### Settings and environment output

```sh
lootbox lhost [show|set <host>|clear]
lootbox lport [show|set <port>|clear]
lootbox status          # show state path, env path, and active values
lootbox env             # print the shell exports (for eval / source)
lootbox --version
```

`lport` accepts integers from 1 to 65535. `lhost` and every collection value
must be non-empty single lines without control characters.

### Security and lifecycle commands

```sh
# Encrypt the state store at rest (prompts for a passphrase, or use env vars below)
lootbox encrypt

# Remove at-rest encryption (confirmation required; --yes for scripts)
lootbox decrypt --yes

# Clear active env vars and remove env.sh, keeping stored entries
lootbox deactivate --yes

# Also print shell commands so you can clear your current shell:
eval "$(lootbox deactivate --yes --shell)"

# Permanently shred and delete the state store and env file
lootbox nuke --yes
eval "$(lootbox nuke --yes --shell)"
```

`deactivate` and `nuke` refuse to run in non-interactive mode unless `--yes`
is passed. On an interactive terminal they prompt for confirmation (`nuke`
requires typing `NUKE`). `deactivate --shell` and `nuke --shell` print
`unset LB_IP ...` (plus legacy `LB_TARGET`/`LB_DOMAIN`) lines to stdout for
scripting; normal output is a short status message.

`encrypt` uses AES-256-GCM with a key derived from your passphrase via scrypt.
The passphrase is read from `LOOTBOX_PASSPHRASE_FILE`, `LOOTBOX_PASSPHRASE`,
or an interactive hidden prompt (prefer the prompt or a `0600` passphrase
file; environment variables can be visible to other processes). Once encrypted,
all CLI and TUI operations decrypt on demand and re-encrypt on save.

## Storage and configuration

By default, state lives at:

```
${XDG_DATA_HOME:-~/.local/share}/lootbox/lootbox.json      # Default lootbox
${XDG_DATA_HOME:-~/.local/share}/lootbox/lootbox-<id>.json # additional lootboxes
${XDG_DATA_HOME:-~/.local/share}/lootbox/lootboxes.json    # lootbox registry
${XDG_DATA_HOME:-~/.local/share}/lootbox/env.sh            # active lootbox exports
```

On first start a `Default` lootbox is created and used automatically. Existing
single-lootbox state files are treated as the `Default` lootbox with no
migration needed. `deactivate` applies to the active lootbox; `nuke` shreds and
removes every lootbox file, the registry, and the env file.

| Environment variable | Purpose |
| --- | --- |
| `LOOTBOX_STATE` | Override the JSON state file path |
| `LOOTBOX_ENV_FILE` | Override the generated `env.sh` path (defaults to `env.sh` beside the state file) |
| `XDG_DATA_HOME` | Base data directory when `LOOTBOX_STATE` is not set |
| `LOOTBOX_PASSPHRASE` | Passphrase for an encrypted store (non-interactive use; may be visible in process env) |
| `LOOTBOX_PASSPHRASE_FILE` | Read the passphrase from a file instead (recommended for automation; use mode `0600`) |

Both files are written atomically with mode `0600`, and the containing
directory is created with mode `0700`; existing state files with looser
permissions are tightened on load. By default the JSON store is plaintext, so
run `lootbox encrypt` for client work or any shared system.

The generated `env.sh` necessarily contains plaintext exports for the
currently active values so your shell can source it; it only contains active
values, never the full loot store. Run `deactivate` or `nuke` when switching
projects or finishing an engagement. Note that `shred` is best-effort on
copy-on-write filesystems, SSDs, snapshots, and backups; full-disk encryption
is still recommended.

### Other protections

- Password masking is the default in both TUI and CLI; `--reveal` is explicit.
- New values reject control characters; displayed values and notes are
  sanitized to strip terminal escape sequences from existing or imported data.
- `env.sh` is removed by `deactivate` and shredded with the store by `nuke`.
- Legacy `LB_TARGET`/`LB_DOMAIN` variables are explicitly unset by generated
  env scripts after migrating to `LB_IP`/`LB_URL`.
- `nuke` can destroy an encrypted store without needing the passphrase.
- Avoid `--password` on shared machines; use the prompt or `--password-stdin`.
- Active environment variables and decrypted values necessarily exist in
  process memory while in use; don't run on untrusted machines.

The current JSON schema (version 3) is:

```json
{
  "version": 3,
  "hosts": [{"id": 1, "ip": "10.10.10.10", "url": "corp.local", "note": "initial host"}],
  "active_host": 1,
  "credentials": [{"id": 1, "username": "alice", "password": "s3cret!", "hash": "", "domain": "CORP", "note": "share"}],
  "active_credential": 1,
  "lhost": "10.10.14.20",
  "lport": "4444"
}
```

Version 1 state files with `targets`/`domains` are migrated automatically on
load: IP-like targets become IP fields, other targets and domains become URL
fields, and active target/domain entries are combined when complementary.

## Development

```sh
make test       # go test ./...
make race       # go test -race ./...
make vet        # go vet ./...
make check      # gofmt, vet, and tests
make build      # versioned binary in dist/lootbox
```

CI (`.github/workflows/ci.yml`) runs formatting, module tidiness, `go vet`,
tests (including the race detector on Linux), and builds on Linux, macOS, and
Windows.

## Releasing

Releases are built by GoReleaser in GitHub Actions
(`.github/workflows/release.yml`). Push a version tag:

```sh
git tag v1.0.0
git push origin v1.0.0
```

The workflow builds static binaries for Linux, macOS, and Windows on amd64 and
arm64, creates archives and `checksums.txt`, and publishes a GitHub Release.
Version, commit, and build date are injected into the binary via `-ldflags`.

## License

Licensed under the Apache License, Version 2.0. See [LICENSE](LICENSE) for the
full license text.
