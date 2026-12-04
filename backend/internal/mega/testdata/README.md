# MEGA test data

- `observed/`: output of MEGAcmd 2.7.1 (`megacmd_2.7.1-1.1`, Debian 12) in the
  DLTree image while signed out, captured with `docker run`. The login
  outputs come from made-up addresses: `user@example.com` answers "unconfirmed
  account" (exit 13), an unused address answers "invalid email or password"
  (exit 9). Signed-out `whoami` and `df` exit 57. The `get-*` and
  `transfers-*` files come from made-up links and an empty queue:

  | File | Command | Exit |
  | --- | --- | --- |
  | `get-not-found.stderr` | `mega-get -- https://mega.nz/file/AAAAAAAA#<43 x B> /tmp/dest` (also an old-style `#!` link, a link without a key, a malformed handle, and a `mega.example` link) | 9 |
  | `get-folder-not-found.stderr` | `mega-get https://mega.nz/folder/AAAAAAAA#<22 x B> /tmp/dest` | 9 |
  | `get-bad-link.stderr` | `mega-get https://mega.nz/file/AAAAAAAA#BBBB /tmp/dest` | 2 |
  | `get-not-a-link.stderr` | `mega-get not-a-link /tmp/dest` | 57 |
  | `get-missing-destination.stderr` | `mega-get <link> /tmp/nope/deeper` | 55 |
  | `get-dash-argument.stderr` | `mega-get -x /tmp/dest` | 51 |
  | `transfers-empty.stdout` | `mega-transfers --only-downloads --limit=100000 --output-cols=TAG,DESTINYPATH --col-separator=\|` with nothing queued | 0 |
  | `transfers-cancel-all.stdout` | `mega-transfers --only-downloads -c -a` | 0 |
  | `transfers-cancel-unknown.stderr` | `mega-transfers -c 12345` | 53 |

- `derived/`: outputs the tests cannot observe without a real account or a
  real file, written from MEGAcmd 2.7.1's source (`src/megacmdexecuter.cpp`,
  `whoami`, `df`, `login`, `actUponLogin`, `get`, `transfers`,
  `downloadNode`; `src/listeners.cpp` for the quota notice;
  `src/client/megacmdclient.cpp` for the progress bars and broadcast
  messages; `src/megacmdshell/megacmdshellcommunications.cpp` for the
  client's server-down texts). Numbers and names are synthetic.
  `login-mfa-empty.stderr` is a guess: the source does not show what the SDK
  answers for an empty code, and DLTree only relies on the prompt before it.
  The box in `get-quota-wait.stderr` follows `printCenteredContents` at 79
  columns; only its first words matter. `docs/design/downloads.md` lists the
  exit code that goes with each `get-*` file.
- `fakemega/`: fake `mega-*` commands that replay these files for the status
  and login tests. `fake.sh` keeps a session in `$FAKE_MEGA_STATE` and records
  each command's arguments there.
- `fake-megacmd/`: the stateful fake MEGAcmd for downloads, used by the
  `Get` and transfer tests, by `internal/downloads`, and by integration runs
  of the image. Its README describes it.
