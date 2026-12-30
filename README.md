# sshdeck-app

The graphical [sshdeck](https://github.com/holdemlab/sshdeck): a session tree, terminal tabs, keys and tunnels for Linux, Windows,
macOS and Android 15+.
Go, [Wails](https://wails.io) v3.2.0, xterm.js and Preact over [sshdeck-core](https://github.com/holdemlab/sshdeck-core).

## Install

Download from [GitHub Releases](https://github.com/holdemlab/sshdeck-app/releases/latest). Each desktop system has a
portable copy, which runs from wherever you put it, and an installable one.

| System | Portable | Installable | Updates itself |
|---|---|---|---|
| Linux, x86-64 | `sshdeck-app_linux_amd64.tar.gz` | `sshdeck-app_linux_amd64.deb`, `sshdeck-app_linux_amd64.rpm` | the portable copy |
| Windows, x86-64 | `sshdeck-app_windows_amd64.zip` | `sshdeck-app_windows_amd64_setup.exe` (per user, no administrator rights) | both |
| macOS, Intel and Apple silicon | `sshdeck-app_darwin_universal.zip` | `sshdeck-app_darwin_universal.dmg` | a copy in a folder you may write to |
| Android 15+, arm64 | | `sshdeck-app_android_arm64.apk` | no |

The `.deb` and `.rpm` installs update through the system's package manager, see [Updates](#updates). Any other copy
updates itself only where it may write: `/Applications` for a standard macOS user, for example, gets the link to the
release page instead. After a self-update on Windows, the list of installed apps keeps showing the old version until
the next setup run.

The APK is signed with the project's release key; a release built without that signing key has no APK. A copy you
built yourself is signed with another key, so Android does not install the release over it. First export the
encrypted backup (Settings, Security), then uninstall the old copy, which deletes its data, install the APK and
import the backup.

Requirements:

- Linux: glibc 2.39 or newer with GTK 4 and WebKitGTK 6.0 (Ubuntu 24.04+, Fedora 40+);
- Windows 10 or newer with the WebView2 runtime (the installer fetches it when it is missing);
- macOS 12 or newer.

The other files of a release, `update_linux_amd64` and `update_windows_amd64.exe`, are what the app downloads when it
updates itself.

The APK is signed with the release key; the desktop files are not signed. On Windows, SmartScreen warns about the installer and the program: choose "More info",
then "Run anyway". On macOS, Gatekeeper refuses the first start: right-click the app and choose Open, or run
`xattr -dr com.apple.quarantine sshdeck.app`. On macOS 15 and newer, allow it under System Settings, Privacy and
Security.

To check a download, take `SHA256SUMS` from the same release into the same folder:

    sha256sum --check --ignore-missing SHA256SUMS      # Linux
    shasum -a 256 --check --ignore-missing SHA256SUMS  # macOS
    Get-FileHash sshdeck-app_windows_amd64_setup.exe   # Windows PowerShell: compare with the line in SHA256SUMS

## Updates

sshdeck looks for a newer version once when it starts, in the background and without a word if there is none or the
check fails; "Check for updates when sshdeck starts" in Settings, General turns that off. In Settings, About, "Check
for updates" looks at once. The only requests go to GitHub: the release from api.github.com, then its files. Nothing
is installed without asking: installing ends every session and tunnel and restarts the app.

A copy installed from the `.deb` or `.rpm` updates with the same button: it downloads the new package, the system
asks for an administrator's password in its own window, and `apt-get` or `dnf` installs it. That needs `pkexec` with
a polkit agent (the usual desktops have one) and `apt-get` or `dnf`; without them, open the release page and install
the package by hand. On Android the button opens the release page.

The app installs only a download that matches the release's `SHA256SUMS`. That checksum is not a signature: it
protects against a damaged or swapped download, not against a compromised GitHub account.

## Build and run

Linux (needs GTK 4 and WebKitGTK 6.0 development packages, Go and Node.js):

    bash scripts/build-linux.sh
    bin/sshdeck-app

Android (needs the SDK, an NDK and a JDK; `ANDROID_HOME`, `ANDROID_NDK_HOME` and `JAVA_HOME` override the defaults):

    bash scripts/build-android.sh             # bin/sshdeck.apk
    bash scripts/build-android.sh --install   # and install and start it with adb

The default APK is a release build signed with the debug keystore: good for your own phone, not for publishing.
A debug build (`--debug`) writes call payloads, passwords included, to logcat. **Never use it with real passwords.**

For work on the page in a browser: `bash scripts/dev-server.sh`. It serves the whole API on localhost without
authentication, with its data in `.tools/dev-data`.

## Desktop integration

On Windows and macOS, closing the window always hides it to the tray. On Linux, closing the window hides it: the icon stays in the system tray and sessions and tunnels keep working.
A click on the icon shows the window; its right-click menu has Show, Hide and Quit, and Quit ends the app and
every session. When a newer version is known, the tray icon gets a mark and its menu an "Update…" item.
Where there is no system tray, closing the window quits. Starting sshdeck again while it runs shows
the running window (one instance per data directory).

    bash scripts/install-desktop.sh               # application menu entry and icons
    bash scripts/install-desktop.sh --uninstall   # removes them

The script writes `applications/io.github.holdemlab.sshdeck.desktop` and the icons under `icons/hicolor/`, in
`$XDG_DATA_HOME` or `~/.local/share`. The entry points at `bin/sshdeck-app` of this repository (`--bin PATH` for
another binary), so run it again only if the repository moves.

## Tests

    bash scripts/test.sh            # static, go, web, cross, native, e2e
    bash scripts/test.sh vuln       # known vulnerabilities (needs the network)
    bash scripts/test.sh android    # the APK and its permissions

`VERBOSE=1` streams the logs. The browser tests use the installed Google Chrome; `UI=skip` leaves them out.

## Where data lives

`~/.config/sshdeck-app/` on Linux, `%APPDATA%\sshdeck-app\` on Windows, `~/Library/Application Support/sshdeck-app/`
on macOS (or `$SSHDECK_APP_DIR` on all three), the app's private storage on Android:
`sessions.yaml`, `settings.yaml`, `state.yaml`, `known_hosts`, `keys/` and `keys.yaml` (the names of keys and the
list of key files used where they lie). Version 0.4.0 ignores `keys.yaml`: after a downgrade the names and that
list are hidden, not lost.
Passwords and passphrases are never written to disk. sshdeck's own `~/.config/sshdeck` is only read, when you
import its sessions into an empty tree.

## Backup

Settings, Backup exports the settings, the session tree and the known hosts into one `.sshdeck` file, encrypted
with a passphrase of at least 12 characters (Argon2id, XChaCha20-Poly1305). Private keys go in only when you
tick the box: the keys of the app's key store and the key files from your folders that sessions, settings or the
key list use. A file that cannot be read as a private key is left out and reported. Remembered passwords never go
in. The names of keys travel with the backup.

Import either adds to what is there or replaces the settings and sessions; keys and known hosts are only ever
added. When the backup holds keys, on a computer you choose whether they stay in the app's folder or are unpacked
into a folder of your own; on Android they stay in the app. Every reference to a key is rebuilt to where it
landed, and existing files are never overwritten. A key that this device already has, in the app or in a file that
it uses, is not written into the app again: the references point to that file. Into a folder of your own only the
key itself and a plain public key line are written, without any other text of the files, and a name that ssh reads
by itself (such as `config` or `authorized_keys`) gets a number. A backup opened by version 0.4.0 puts all keys
into the app's folder and drops the names. A forgotten passphrase cannot be recovered.

## Fonts

The app carries four terminal fonts, chosen under Settings, Appearance: JetBrains Mono 2.304
(JetBrains/JetBrainsMono), Fira Code 6.2 (tonsky/FiraCode), IBM Plex Mono 2.5.0 (IBM/plex) and Source Code Pro
2.042 (adobe-fonts/source-code-pro). All are under the SIL Open Font License 1.1 and unmodified. The licence
texts are in `frontend/public/fonts/*-OFL.txt` and inside the app under `/fonts/`.

The terminal colour schemes are the names and colour values of the
[kitty-themes](https://github.com/kovidgoyal/kitty-themes) collection.

## Not in this version

Touch selection and copy on a phone, duplicating and drag-and-drop in the tree,
auto-reconnect, split panes, SFTP, saving tunnels added at run time,
a confirmation when the app is quit while sessions are connected, signed and notarized desktop builds, background update
checks, arm64 builds for Linux and Windows.

## Contributing and security

Bug reports, ideas and pull requests are welcome: see [CONTRIBUTING.md](CONTRIBUTING.md) and the
[code of conduct](CODE_OF_CONDUCT.md). Please report
security problems privately, as described in [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE). The fonts have their own licence, see [Fonts](#fonts).
