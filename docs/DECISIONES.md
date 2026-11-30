# Decisions

Numbered decisions with their date and reason. Discarded options are
recorded too. Earlier decisions live in `docs/PENDING.md` and the reports in
`docs/`; this file starts with the first-run setup (PENDING section 5).

## D1 — Installer: one `ecofold-setup` binary for Linux (2026-11-28)

The first test build goes to someone with a fresh CachyOS install and nothing
else. They download one file, run it, wait, and restart.

- `cmd/ecofold-setup` carries `ecofold-daemon` and `ecofold-gui` (embedded
  with `-tags bundle` by `make dist`). Without the tag it builds without them
  and needs `-from-dir`, so `go build ./...` still works.
- It runs as the normal user and runs itself again through `/usr/bin/sudo`.
  It installs for `SUDO_USER`.
- It installs the binaries to `/usr/bin`, the reviewed unit
  (`deploy/systemd`, embedded) to `/etc/systemd/system`, a menu entry and an
  icon. It creates the `ecofold` group and adds the user to it. It installs
  Folding@home (D2), enables the units at boot (D4) and runs the GPU-only
  setup (D3). It writes `/var/lib/ecofold-setup/setup.json`, which records
  what it did for `-uninstall`.
- System commands go through absolute paths (`systemctl`, `groupadd`,
  `useradd`, `usermod`, `chown`) with a timeout. The rule against external
  commands is about telemetry in the daemon. The installer runs once,
  through sudo, and is the only binary that installs software. The daemon
  keeps the GPU privileges and the GUI stays unprivileged.
- The visible text is in English, like the GUI.

Discarded:

- **AppImage.** It is meant for one unprivileged desktop app. EcoFold needs
  a root daemon with a systemd unit, a group and the FAH service, so an
  AppImage would still need a separate install step.
- **AUR package now.** It stays the goal for `v0.1.0` (M4). It needs a
  tagged release and stays published, and the AUR `foldingathome` builds
  from source (scons, several minutes). Too much for a one-person test.
- **Tarball + `install.sh`.** It is two steps, and the logic would be in bash
  without tests. The Go installer reuses `internal/fah` and has tests.

## D2 — Folding@home from the official Linux build, pinned SHA-256 (2026-11-28)

This replaces the M4 rule "FAH is installed separately, never bundled". FAH
is still not bundled: the installer downloads it from its official server at
install time.

- URL:
  `https://download.foldingathome.org/releases/public/fah-client/debian-10-64bit/release/fah-client_8.5.6-64bit-release.tar.bz2`.
- FAH publishes no checksum or signature, so the SHA-256 measured on
  2026-11-28 is pinned in `cmd/ecofold-setup/fah.go`:
  `27de4698d2759f05e8f61642a4719417e1c2c9c8ead02ee2e668b02881600ec1`.
  A mismatch stops the installation before anything of FAH is written. A new
  FAH version means a new URL and hash in a reviewed commit, never `latest`.
- The binary needs glibc, lz4, zlib, libsystemd and `libcuda` from the NVIDIA
  driver, which a CachyOS install with the NVIDIA driver already has.
- It is installed the way the official packages and the AUR do it: the
  `fah-client` user (in `video`), `/etc/fah-client`, `/var/lib/fah-client`,
  `/var/log/fah-client`, the archive's own `fah-client.service` and the
  official polkit rule (keep awake).
- A client that already answers on `127.0.0.1:7396` (Docker) or is already on
  disk (`/usr/bin/fah-client`, for example from the AUR) is kept as it is,
  with its `config.xml`.

Discarded:

- **AUR `foldingathome`.** It builds from source and needs paru and the build
  dependencies.
- **Docker** (`linuxserver/foldingathome`). It needs Docker and
  `nvidia-container-toolkit`, which a fresh install does not have.

## D3 — GPU only: `config.xml` plus `ecofold-daemon -setup-fah` (2026-11-28)

The behavior below was read in the client source (`fah-client-bastet`,
`Group.cpp`, `Config.cpp`, `App.cpp`):

- On its first run, the default resource group takes `cpus` from the options
  (`config.xml`). Once the group is stored in `client.db`, `client.db` wins.
  This is why the reinstalled CachyOS started with `cpus: 11` (12 threads
  minus one, `getDefaultCPUs`).
- A new group starts paused (`"paused": true`) with no GPU enabled
  (`"gpus": {}`). `config.xml` cannot enable a GPU, because the GPU ids only
  exist after detection.

What EcoFold does:

1. The installer writes `config.xml` with `<cpus v="0"/>`, plus `user` and
   `team` if they were given (D5). An existing `config.xml` is not touched.
2. `ecofold-daemon -setup-fah` is a one-shot command, like `-pause-fah`. It
   waits up to 2 minutes (`-setup-fah-wait`) for FAH to answer and report a
   supported NVIDIA GPU. It then sends
   `{"cmd":"config","config":{"groups":{"": {"cpus":0,"gpus":{"gpu:01:00:00":{"enabled":true}}}, ...}}}`,
   listing the other groups unchanged and keeping the default group's other
   GPU entries. It confirms the change on a fresh snapshot and sends `fold`.
   It opens no socket and does not touch the GPU.

The PENDING proposal was that the GUI asks once with a "Start folding"
button. It was not built. The person installing already chose EcoFold in
order to fold, and the same command can back a GUI button later.

Still open (PENDING section 5): the daemon reported `cpus: 11` after the Web
Control set the CPUs to 0. Not checked yet.

## D4 — Start at boot, on by default (2026-11-28)

- The installer shows the question as a ticked box,
  `[x] Start EcoFold when the computer starts`. Enter keeps it on.
- When it is on, `fah-client.service` and `ecofold-daemon.service` are
  enabled (`systemctl enable`), and the GUI gets an XDG autostart entry,
  `~/.config/autostart/ecofold-gui.desktop` with `Exec=/usr/bin/ecofold-gui
  -hidden`, so it opens in the tray. When it is off, the units are disabled
  and only started now.
- The GUI has a **Startup** card with the checkbox "Start EcoFold when I log
  in". It adds or removes only the GUI's entry (`internal/autostart`),
  without privileges. On macOS the same package writes a LaunchAgent.
- The services cannot be switched from the GUI, because that needs root.
  Use `sudo systemctl disable fah-client ecofold-daemon` instead.
- The `ecofold` group applies at the next login, so the installer ends by
  asking for a restart instead of opening the GUI.

## D5 — EcoFold account: placeholder; Folding@home name optional (2026-11-28)

> The account question was removed on 2026-11-30 (D7). The Folding@home
> name and team below still apply.

- The installer asks "Continue without an account" or "Sign in to EcoFold".
  Sign-in does not exist yet: the installer says so and continues. The
  choice is recorded in `setup.json` (`"account": "none"` or
  `"sign_in_pending"`).
- Nothing is sent anywhere. The ranking will handle personal data (Ley
  21.719), so when the EcoFold web service exists, the sign-in must ask for
  explicit consent. The GUI's leaderboard opt-in stays as it is.
- The Folding@home name and team are optional (Enter means Anonymous and
  team 0). They go into `config.xml`. FAH does not need an account to fold.

## D6 — Distribution of the preview: `curl | bash` and a GitHub pre-release (2026-11-29)

- The first test build is the pre-release `v0.1.0-preview.1`. Its assets are
  `ecofold-setup` and `ecofold-setup.sha256`, both from `make dist` on
  CachyOS.
- The one-line install is
  `curl -fsSL https://raw.githubusercontent.com/Stellexd/ecofold/v0.1.0-preview.1/install.sh | bash`.
  The URL points at the tag, not at a branch, so the script cannot change
  under it. `install.sh` downloads both assets, checks the SHA-256 with
  `sha256sum`, and runs the installer with its input from `/dev/tty`. Under
  `curl | bash` standard input is the script itself, so the questions would
  otherwise read the script. Everything runs inside `main()`, so a download
  cut halfway runs nothing. The script never calls sudo; the installer does.
- The checksum comes from the same release as the binary. That catches a
  broken or cut download, not a compromised GitHub account. A signature is
  left for `v0.1.0`.

Discarded:

- **npx / npm.** A fresh CachyOS has no Node or npm, so the user would
  install Node first. It would also publish an npm package, public and hard
  to withdraw, only to wrap a Go binary.

## D7 — No EcoFold account question in the installer (2026-11-30)

- The installer asks three questions only: the Folding@home name
  (Enter = Anonymous), the team number (Enter = 0) and "Start EcoFold when the
  computer starts" (Enter = yes, ticked by default as in D4).
- The "Continue without an account / Sign in to EcoFold" question (D5) is
  gone, and so are `accountChoice` and the `account` field of `setup.json`.
  Sign-in did not exist: option 2 only said so and went on, which looks like
  unfinished work to someone testing the preview. A `setup.json` written by
  `v0.1.0-preview.1` still reads fine; the extra field is ignored.
- The ranking is planned as Zero-Login: an opt-in in the GUI, with explicit
  consent under Ley 21.719. If an account ever exists, it is offered there,
  not in the installer.

Discarded:

- **Keep the question as a placeholder.** It added a step that does nothing
  and a promise with no date.

## D8 — Second test build: `v0.1.0-preview.2` (2026-11-30)

- `v0.1.0-preview.2` replaces `v0.1.0-preview.1` as the build to try. It
  carries the installer without the account question (D7). `install.sh`,
  the README and the bug report form point at the new tag.
- The assets of `v0.1.0-preview.1` are not replaced. That tag points at the
  code that asks the question, and its binary was already downloaded: a new
  binary under the same tag would no longer match its source (GPLv3), and
  the published SHA-256 would change under people who checked it.
- `-uninstall` from the new `install.sh` also removes a `v0.1.0-preview.1`
  install: it reads the same `setup.json` and the same paths.
- The tag goes on the commit `make dist` builds from on CachyOS, so the
  release binary matches the tagged source. As in D6, the assets are
  `ecofold-setup` and `ecofold-setup.sha256`.

Discarded:

- **Replace the assets of `v0.1.0-preview.1`.** See the second point.

## D9 — `v0.1.0-preview.3`: automatic eco limit and uninstall hint (2026-11-30)

- **Eco limit = 85 % of the GPU's default limit** when `-eco-watts` is not
  given (or is 0): `round(default × 0.85)`, halves up, clamped to the
  device `[Min, Max]` (`daemon.AutoEcoWatts`). The RTX 5060 keeps 123 W
  (145 W default); an RTX 4090 gets 383 W instead of its 150 W minimum, and
  a 115 W card is capped (98 W, or its minimum) instead of left at its
  default, as the fixed 123 W did. With no default
  reported it takes 85 % of the maximum. `-eco-watts N` stays as the manual
  override, used as given and only clamped.
- The value is still not saved on disk: a slider change lasts until the
  daemon restarts. Saving it (and the pause list) is left for a later
  release.
- The installer ends with the full uninstall command through `install.sh`
  (`curl … | bash -s -- -uninstall`), because a `curl | bash` install
  leaves no `ecofold-setup` on disk. The tag lives in `releaseTag`
  (`cmd/ecofold-setup/main.go`); `TestReleaseTagMatchesInstallScript` fails
  if `install.sh` points at another one.
- As in D8, `install.sh` and the README move to the new tag on `develop`,
  and reach `main` only once the release exists.

Discarded:

- **Keep 123 W fixed and document it.** Large GPUs folded at a third of
  their power and small ones were not capped at all.
- **Install `ecofold-setup` to `/usr/bin` for `-uninstall`.** It is a 51 MB
  copy of binaries that are already installed, only to remove them.

## D10 — `v0.1.0-preview.4`: Folding@home waits for the network at boot (2026-11-30)

- Cold boot test of preview.3 on CachyOS: `fah-client` started at 05:18:58,
  before the network. Its requests for work failed with `DNS lookup
  failed` and then `Network is unreachable` (05:19:04), and the client never
  retried: it stayed at *idle, waiting for a work unit* until it was
  restarted. `network-online.target` was reached at 05:19:03. The official
  unit only has `After=network.target`, which does not wait for a route.
- `ecofold-setup` writes the drop-in
  `/etc/systemd/system/fah-client.service.d/ecofold-network.conf` with
  `Wants=` and `After=network-online.target`, for a Folding@home it
  installs and for one from a package (AUR). It is a separate file, so the
  unit from the FAH archive or the package is never edited. A client in
  Docker gets nothing: there is no `fah-client` unit on the host.
- `-uninstall` removes the drop-in, whether Folding@home is removed or
  kept, and the `fah-client.service.d` folder only if it is left empty.
- Known limitation, in the README: if the network drops while the client
  asks for work, FAH 8.5.6 can still stop retrying. The fix is
  `sudo systemctl restart fah-client`.

Discarded:

- **Edit the official unit.** A package upgrade would overwrite it, and it
  is not EcoFold's file.
- **Restart `fah-client` from the daemon when it idles.** The daemon would
  need to tell a stuck client from one that has no work to give, and to
  manage a unit it does not own. Left for later if reports show it is
  still needed.

## D11 — `v0.1.0-preview.5`: wait for an IPv4 route, and Ctrl-C at the questions (2026-11-30)

- Cold boot test of preview.4 on CachyOS: the drop-in worked
  (`fah-client` started right after `network-online.target`, 05:36:01),
  but the client still got `Network is unreachable`. NetworkManager reports
  the network online with the first address, and this router hands out
  IPv6 (05:35:59.9) before IPv4 (05:36:02.6). The Folding@home assignment
  servers only have IPv4 addresses, and FAH 8.5.6 does not retry.
- The drop-in adds an `ExecStartPre` that waits up to 60 s for an IPv4
  default route in `/proc/net/route`, with `/bin/sh` alone. It always exits
  0 and is prefixed with `-`, so the client starts even without IPv4 (an
  IPv6-only network) or if the wait fails. Tested by hand on CachyOS before
  the release: after a cold boot the client started at 05:40:46.7, one
  second after IPv4 (05:40:45.7), and folded with no network error.
  `TestRouteWait` runs the same script with `sh` against a fake routing
  table.
- Ctrl-C during the installer's questions quits at once, as in any
  command: nothing has been changed yet. Before, the installer caught it
  from the start, kept asking, and failed later with `context canceled`.
  Once the installation starts, Ctrl-C still cancels the running step and
  the installer says where it stopped.

Discarded:

- **`ip -4 route` or `nm-online` in the wait.** Not every distribution has
  them at the same path; `/proc/net/route` and `/bin/sh` are always there.
- **`NetworkManager-wait-online` options** (`ipv4.may-fail no` and
  similar). They change the user's network settings, and only for
  NetworkManager.

## D12 — Agent skills stay local, out of the repo (2026-11-30)

- `.agents/` (the agent skills) is no longer tracked and is in
  `.gitignore`, like `AGENTS.md`, `CLAUDE.md`, `.claude/` and `.opencode/`.
  The files stay on each machine.
- `main` had stopped tracking them in `0fcbcf9`, but `develop` versioned
  them again in `be42348`, and resolving the `develop` → `main` conflict
  for #38 in favour of `develop` brought them back to `main`. That
  resolution was a mistake.
- They remain in the history of earlier commits. They hold no secrets, so
  the history is not rewritten (that would need a force push to `main`).
