# Contributing to sshdeck-app

Thanks for helping! Bug reports, ideas, translations and pull requests are all
welcome. For larger changes, open an issue first so we can agree on the
approach before you spend time on it.

## Getting started

You need Go 1.26 or newer, Node 24, bash, a C compiler for the race detector
and, on Linux, the GTK 4 and WebKitGTK 6.0 development packages:

```sh
sudo apt-get install libgtk-4-dev libwebkitgtk-6.0-dev pkg-config
git clone https://github.com/holdemlab/sshdeck-app
cd sshdeck-app
bash scripts/test.sh    # run this before a pull request
```

`scripts/test.sh` runs these lanes, or the one you name:

| Lane | What |
|---|---|
| `static` | gofmt, `go mod tidy`, the syntax of the scripts and of the workflow |
| `go` | vet and tests with the race detector of `./internal/...` |
| `web` | the page's tests and its build |
| `cross` | vet for Android and for the server build |
| `native` | the desktop build |
| `e2e` | the server build, end to end, and the browser tests (needs Google Chrome; `UI=skip` leaves them out) |
| `vuln` | govulncheck; only when named, needs the network |
| `android` | the APK; only when named, needs the Android SDK, NDK and a JDK |

The tests need no network and never touch your own `~/.ssh` or `~/.config`.
`scripts/package.sh` builds the release assets of one platform; it needs
`scripts/install-wails3.sh` first.

## Guidelines

- **Tests first.** New behaviour comes with tests, and a bug fix with a test
  that fails without it. Wait for a condition with a deadline, not with a
  fixed sleep.
- **Layers.** `internal/app` imports no UI toolkit: what the platform does
  arrives through its `Options`. `internal/repocheck` checks this.
- **Texts.** Every text of the page is in English and in Ukrainian.
- **Security.** Passwords and passphrases never reach the disk or logs. Host
  keys are never accepted without asking. When in doubt, ask in the issue.
- **No real network in tests.** Use a local server.
- **Dependencies.** Prefer the standard library. A new dependency needs a
  reason in the pull request.

## Commits and pull requests

Small, focused pull requests are easiest to review. Pull requests are
squash-merged, so **the pull request title becomes the commit message**, and it
decides the next version. Write it in the
[Conventional Commits](https://www.conventionalcommits.org) form:

| Title | Release after the merge |
|---|---|
| `feat!: …`, `fix(update)!: …`, or a `BREAKING CHANGE:` footer | major |
| `feat: …` | minor |
| `fix: …`, `perf: …`, `revert: …` | patch |
| `docs`, `style`, `refactor`, `test`, `chore`, `ci`, `build`, or no type | none |

The scopes are `app`, `page`, `desktop`, `android`, `update`, `ci` and `build`:
`fix(update): …`.

A change is **breaking** if it changes the format of a data file or of a backup,
removes a setting, or renames a release asset (that breaks the updater of
installed copies). Mark it with `!` and describe it in a `BREAKING CHANGE:`
footer. Before 1.0 a breaking change would release v1.0.0, so agree on it in an
issue first.

## CI and releases

`.github/workflows/ci.yml` runs on every pull request and every push to
`master`. `checks` is the one result that must pass; it stands for all the
jobs before it, and `version` computes the version that the packages carry.

| Job | What |
|---|---|
| `static` | `bash scripts/test.sh static` |
| `go` | `bash scripts/test.sh go` |
| `web` | `bash scripts/test.sh web` |
| `desktop` | the `cross` and `native` lanes |
| `e2e` | `bash scripts/test.sh e2e` |
| `vuln` | `bash scripts/test.sh vuln` |
| `windows` | the self-update tests on Windows |
| `package-linux` | the portable archive, `.deb`, `.rpm` and the update payload |
| `package-windows` | the portable archive, the installer and the update payload |
| `package-macos` | the self-update tests on macOS, the app archive and the disk image |
| `package-android` | the `android` lane; on a release, the APK stamped with the version, for `sign-android` |
| `sign-android` | only for a release, after `checks`: signs that APK with the release key |
| `release` | only on `master`, after all the others |

The release is automatic. `release` runs `scripts/publish-release.sh`, which
uses `scripts/auto-tag.sh` to pick the next version from the commits since the
last tag, creates the tag and the GitHub release, and uploads the assets with
their `SHA256SUMS`. Without any tag yet it releases v0.1.0.

A tag cannot be moved. If an upload fails, use "Re-run failed jobs" within 7
days, while the built packages are still kept. "Re-run all jobs" does not help:
it finds the tag, computes no new version and skips `release`, which leaves the
release incomplete and the update check of installed copies failing.

## Android signing key

Every release APK is signed with one permanent key: Android installs an update only if it has the signature of the
installed copy. The `sign-android` job reads it from five secrets of the environment `android-signing`:

| Secret | Value |
|---|---|
| `ANDROID_KEYSTORE_BASE64` | the keystore file, base64 |
| `ANDROID_KEYSTORE_PASSWORD` | the password of the keystore |
| `ANDROID_KEY_ALIAS` | `sshdeck` |
| `ANDROID_KEY_PASSWORD` | the password of the key; with PKCS12 it is the password of the keystore |
| `ANDROID_CERT_SHA256` | the SHA-256 of the certificate, which the signed APK is checked against |

In the repository on GitHub, open Settings, Environments, create `android-signing`, limit its deployment branches to
`master`, and add the five as secrets of that environment, not as repository secrets: a workflow changed in a pull
request then cannot read them.

The owner of the repository creates the key, and nobody else handles it. Run the commands in a directory outside the
repository:

```sh
keytool -genkeypair -v -keystore sshdeck-release.keystore -storetype PKCS12 \
  -alias sshdeck -keyalg RSA -keysize 4096 -validity 10000
keytool -list -v -keystore sshdeck-release.keystore -alias sshdeck | grep SHA256
base64 -w0 sshdeck-release.keystore
```

The `grep` command prints the value of `ANDROID_CERT_SHA256` after `SHA256:`, and `base64` prints the value of
`ANDROID_KEYSTORE_BASE64`.

Keep an offline copy of the keystore and its password, and never commit it. If the key is lost, no update can go over
the installed copies: every user has to export a backup, uninstall and install anew. Whoever gets a leaked key can
sign updates that phones accept.

Without `ANDROID_KEYSTORE_BASE64` a release goes out without the APK, and the job says so in a warning. With the
keystore but a wrong or missing other secret the job fails, and nothing is released until it is fixed.

## License

By contributing, you agree that your contributions are licensed under the
[MIT License](LICENSE).
