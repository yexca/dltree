# Fake MEGAcmd

A stateful stand-in for MEGAcmd: the one fake for every `internal/mega` test
and for integration runs of the image. It never touches the network. Each
`mega-*` script runs `mega-exec <command> <args>`, as the real ones do;
`mega-exec` is bash and needs only coreutils and `sed`, so it runs in the
DLTree image, on Linux, and on macOS.

Point `DLTREE_MEGACMD_DIR` (or `mega.Config.CommandDir`) at a copy of this
directory whose files are executable. Git keeps them `100755`; tests copy them
to a temporary directory with mode `0755` anyway. In the image:

```bash
docker run ... -v "$PWD/backend/internal/mega/testdata/fake-megacmd:/fake-megacmd:ro" \
  -e DLTREE_MEGACMD_DIR=/fake-megacmd dltree:local
```

## Environment

| Variable | Meaning |
| --- | --- |
| `FAKE_MEGACMD_STATE` | Writable directory for the fake's state; default `${TMPDIR:-/tmp}/fake-megacmd-state`. Tests give each fake its own. |
| `FAKE_MEGACMD_MODE` | `server-down`: every command prints MEGAcmd's "Unable to connect to service" texts and exits 255. `slow`: every command sleeps 30 seconds, past any test timeout. `flood`: `mega-version` prints 20,000 bytes and invalid UTF-8. |

The state directory holds `calls` (one line per command: the command name and
its arguments, links included, since this is test data), `session` (the
signed-in email), `argv-<command>` (the last call's arguments, one per
line), and `transfers/<tag>/`, one directory per transfer (`dest`,
`name`, `size`, `written`, `tmp`, `client` and `pid`, `state`).

## `mega-get [-q] [-m] [--] <link> [<dir>]`

A word that does not start with `http` or has none of `#`, `/file/`,
`/folder/` is a cloud path, as in MEGAcmd: `Not logged in.` (exit 57) signed
out, `Couldn't find file` (exit 53) signed in. An unknown option is exit 51.
`<dir>` must be an existing directory, else
`<parent>/ is not a valid Download Folder` (exit 55).

Words in the link choose what happens:

| Link contains | Behavior |
| --- | --- |
| `size-N` | The file has N bytes (default 1,000,000). |
| `slow` | 1 MiB every 0.5 s instead of every 0.01 s. |
| `stall` | Writes the first MiB, then waits forever. |
| `quota` | Writes the first MiB, then the transfer waits for quota: the client prints MEGAcmd's boxed `Transfer quota exceeded.` notice on stderr and keeps waiting, as the real client does. |
| `quotanow` | `Transfer not started. Transfer quota exceeded. ...` on stdout, exit 17. |
| `gone` | `Failed to get public node: Not found`, exit 9. |
| `badlink` | `Failed to get public node: Invalid argument` and `The link provided might be incorrect: <link>`, exit 2. |
| `fail` | Writes the first MiB, then `Download failed. error code: Failed permanently`, exit 5. |

Otherwise the transfer starts in a background process of its own (its own
process group, none of the client's output), like a transfer in MEGAcmd's
server. It writes `<dir>/.getxfer.<client pid>.1.mega` in 1 MiB steps, then
renames it to `<name>.bin`, where `<name>` is the link's last path segment
before `#` (other characters than letters, digits, `.`, `_`, `-` become `_`);
an existing file of that name gives `<name> (1).bin` and so on. Meanwhile the
client prints `TRANSFERRING ||...||(x/y KB: p %)` lines ending in `\r` on
stderr; at the end it prints `Download finished: <path>` and exits 0.

Killing the client leaves the transfer running until `mega-transfers -c`
cancels it. A canceled transfer whose client still waits makes the client
print `Download failed. error code: Incomplete` and exit 13, as MEGAcmd does.

## `mega-transfers`

- `-c <tag>`: cancels a running transfer (its process group is killed and its
  temporary file removed); `Transfer <tag> cancelled successfully.`. An unknown
  tag is `Could not find transfer with tag: <tag>`, exit 53.
- `-c -a`: cancels every running transfer; `Download transfers cancelled
  successfully.`, plus the upload line without `--only-downloads`.
- Listing: running transfers in tag order, at most `--limit=N` (default 10,
  then ` ...  Showing first N transfers ...`). `--output-cols=` picks from
  `TYPE`, `TAG`, `SOURCEPATH`, `DESTINYPATH`, `PROGRESS`, `STATE`;
  `--col-separator=` joins them. The first line is the header; with no
  transfer the output is one empty line, as MEGAcmd's. `DESTINYPATH` is
  `<dir>/<name>.bin`.

## Other commands

`mega-version` prints `MEGAcmd version: 2.7.1.1: code 2070101`. `mega-whoami`
and `mega-df` answer as MEGAcmd does signed in and signed out (exit 57);
signed in, `mega-df` prints `../derived/df-signed-in.stdout`.

`mega-login [--auth-code=N] [--] <email> <password>` signs in, except when
signed in already (exit 54) or when the password asks for a failure, with
the texts in `../observed` and `../derived`:

| Password | Behavior |
| --- | --- |
| `wrongpassword` | `Login failed: invalid email or password`, exit 9. |
| `unconfirmed...` | `Login failed: unconfirmed account. ...`, exit 13. |
| `echo-secret...` | A failure whose text repeats the password, exit 1, for redaction tests. |
| `mfa-...` | Without `--auth-code`, the code prompt, then `Failed to Login: Invalid argument` once stdin ends, exit 2. A code other than `123456`: `Login failed: incorrect authentication`, exit 7. |
`mega-logout` cancels every transfer, as MEGAcmd's logout tears down the
SDK's transfer queues, and prints `Logging out...`. The first command for a
state directory prints MEGAcmd's `[Initiating MEGAcmd server in background.
...]` notice on stderr.

## Differences From MEGAcmd

No server process and no network; tags count from 1 per state directory;
folder links download one file, like file links; `PROGRESS` is
`<p>.00% of <size> B`; `--show-completed` and pause and resume are not
supported.
