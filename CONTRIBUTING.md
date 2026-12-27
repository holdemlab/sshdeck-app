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
| `release` | only on `master`, after all the others |

The release is automatic. `release` runs `scripts/publish-release.sh`, which
uses `scripts/auto-tag.sh` to pick the next version from the commits since the
last tag, creates the tag and the GitHub release, and uploads the assets with
their `SHA256SUMS`. Without any tag yet it releases v0.1.0.

A tag cannot be moved. If an upload fails, use "Re-run failed jobs" within 7
days, while the built packages are still kept. "Re-run all jobs" does not help:
it finds the tag, computes no new version and skips `release`, which leaves the
release incomplete and the update check of installed copies failing.

## License

By contributing, you agree that your contributions are licensed under the
[MIT License](LICENSE).
