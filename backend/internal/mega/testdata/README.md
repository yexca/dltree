# MEGA test data

- `observed/`: output of MEGAcmd 2.7.1 (`megacmd_2.7.1-1.1`, Debian 12) in the
  DLTree image while signed out, captured with `docker run`. The login
  outputs come from made-up addresses: `user@example.com` answers "unconfirmed
  account" (exit 13), an unused address answers "invalid email or password"
  (exit 9). Signed-out `whoami` and `df` exit 57.
- `derived/`: outputs the tests cannot observe without a real account,
  written from MEGAcmd 2.7.1's source (`src/megacmdexecuter.cpp`, `whoami`,
  `df`, `login`, `actUponLogin`; `src/megacmdshell/megacmdshellcommunications.cpp`
  for the client's server-down texts). Numbers are synthetic.
  `login-mfa-empty.stderr` is a guess: the source does not show what the SDK
  answers for an empty code, and DLTree only relies on the prompt before it.
- `fakemega/`: fake `mega-*` commands that replay these files. `fake.sh` keeps
  a session in `$FAKE_MEGA_STATE` and records each command's arguments there.
