# Security policy

sshdeck-app handles SSH credentials and decides which servers to trust, so
security reports are taken seriously.

## Reporting a vulnerability

Please **do not open a public issue**. Report it privately through GitHub:
[Security → Report a vulnerability](https://github.com/holdemlab/sshdeck-app/security/advisories/new).

Include what you found, how to reproduce it, the app version (Settings, About),
the system and the impact as you see it. You will get an answer within a week.
Once a fix is released, the advisory is published with credit to you, unless
you prefer otherwise.

## Supported versions

Fixes go into the latest release. Before 1.0 there are no backports to older
versions.

## Scope

Especially interesting:

- host key verification: accepting a changed or unknown key without a prompt;
- credentials: passwords, passphrases or private keys reaching the disk
  unencrypted, logs or another process;
- backup files: reading or changing one without its passphrase;
- output or messages from a server that run script in the app's page or call
  its API;
- updates: installing a file that is not the release asset, or whose checksum is
  missing or wrong;
- jump hosts and tunnels: connecting through or exposing something other than
  what was configured.

By design, and not a vulnerability: the desktop files of a release are not
signed (the Android APK is), so an update is checked against the SHA-256 sums of
its GitHub release only; with "Remember passwords" on, accepted
passwords stay in memory until the app ends; debug builds of the Android app
log call payloads; and `scripts/dev-server.sh` serves the whole API on
localhost without authentication, for development only. A program in a terminal,
so a server too, may replace the text of the clipboard while its tab is in use,
but never read it, and a setting switches this off.

Problems in the connection code itself belong to
[sshdeck-core](https://github.com/holdemlab/sshdeck-core/security/advisories/new);
if you are not sure, report them here.
