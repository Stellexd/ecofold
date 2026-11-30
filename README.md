# 🌱 EcoFold

Smart GPU power limiter and game-aware scheduler for **Folding@home**. Donate compute without losing FPS or roasting your GPU.

- **Lowers the GPU power limit to about 85 % of its default while Folding@home folds**, so donating compute runs cooler, quieter and cheaper.
- **Pauses folding and gives the GPU back its full power limit when a game starts.** It detects Steam/Proton games and other heavy GPU or CUDA load, plus any app on your pause list.
- **Resumes folding on its own** about 2 minutes after the game closes, and puts the eco limit back.

## Architecture
- **`cmd/ecofold-daemon`**: Privileged background service managing GPU TDP via NVML and container/FAH state.
- **`cmd/ecofold-gui`**: Lightweight cross-platform system tray interface.

See [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md), [docs/GPU_PROVIDER.md](docs/GPU_PROVIDER.md), [docs/MACOS_TELEMETRY.md](docs/MACOS_TELEMETRY.md), and [docs/ROADMAP.md](docs/ROADMAP.md) for details.

## Install on Linux (preview)

For x86_64 PCs with an NVIDIA GPU, its driver loaded and systemd (tested on CachyOS). The `ecofold-setup` installer carries the daemon and the GUI, downloads the official Folding@home client (its SHA-256 is pinned in the installer), sets it to fold on the GPU only and starts everything at boot.

```bash
curl -fsSL https://raw.githubusercontent.com/Stellexd/ecofold/v0.1.0-preview.5/install.sh | bash
```

The script downloads `ecofold-setup` from the [v0.1.0-preview.5 release](https://github.com/Stellexd/ecofold/releases/tag/v0.1.0-preview.5), checks its SHA-256 and runs it; the installer asks for your sudo password once. To do it by hand instead, download `ecofold-setup` from the release and run:

```bash
chmod +x ecofold-setup
./ecofold-setup
```

Folding@home needs an internet connection: it downloads each work unit and uploads the result (roughly hundreds of MB a day on a fast GPU). Keep that in mind on a metered connection.

Restart the computer when it finishes.

To remove it, run the same one-line command with `-uninstall` (it does not need the installer on disk):

```bash
curl -fsSL https://raw.githubusercontent.com/Stellexd/ecofold/v0.1.0-preview.5/install.sh | bash -s -- -uninstall
```

If you downloaded `ecofold-setup` by hand, `./ecofold-setup -uninstall` does the same. To build the installer yourself on Linux, run `make dist`; the file is written to `bin/ecofold-setup`. Details are in [docs/DECISIONES.md](docs/DECISIONES.md) (D1–D11).

## Known limitations

### Linux preview (v0.1.0-preview.5)

- **Tested on one setup only:** CachyOS with an RTX 5060 (driver 620.x), KDE Plasma on Wayland. Other distributions, desktops and GPUs should work but have not been tried. Reports are welcome; see [Reporting a problem](#reporting-a-problem).
- **NVIDIA only, x86_64 only.** AMD and Intel GPUs are not supported. The installer stops if the NVIDIA driver is not loaded.
- **GNOME shows no tray icon** without the [AppIndicator extension](https://extensions.gnome.org/extension/615/appindicator-support/). EcoFold keeps working in the background. Open the window from the application menu.
- **Laptops with hybrid graphics (Optimus):** the driver often refuses power limit changes on laptop GPUs. Folding and game detection still work, but the eco limit may not apply.
- **Several NVIDIA GPUs:** Folding@home folds on all of them, but EcoFold controls the power limit of the first one only (device 0).
- **The eco power limit is about 85 % of your GPU's default limit** (123 W on a 145 W RTX 5060, 383 W on a 450 W RTX 4090), kept inside the range the card allows. On a card whose minimum limit is above that, EcoFold uses the minimum, so it saves less. Change it with the slider in the window. **Your change is not saved yet:** after a restart it goes back to 85 %, and the pause list is cleared too.
- **Game detection thresholds are not calibrated yet** (45 % GPU, 25 % with 1500 MiB of VRAM). A game or app may pause folding when it should not, or may not pause it. The pause list in the window covers apps that must always stop folding.
- **An existing Folding@home is reconfigured.** If FAH is already installed or running (Docker included), the installer keeps it, but it sets it to GPU only with 0 CPUs and starts folding. CPU folding you had set up stops. Uninstalling does not bring that configuration back: set the CPUs again in the [Folding@home web app](https://app.foldingathome.org).
- **Folding@home 8.5.6 can stop asking for work after a network error.** If the network drops while the client is asking for a work unit ("Network is unreachable" in `/var/log/fah-client/log.txt`), it stays at *idle, waiting for a work unit* and does not retry. EcoFold makes the client wait at boot until the network has an IPv4 route (up to 60 s), which avoids the common case. If it happens anyway, run `sudo systemctl restart fah-client`.
- **Root is needed** for the daemon. NVML only lets root change the power limit. The GUI runs as your user. When the daemon stops, it restores the default power limit (`ExecStopPost`).
- **Uses internet:** Folding@home downloads work units and uploads results, roughly hundreds of MB a day on a fast GPU.
- **No accounts and no telemetry yet.** EcoFold sends nothing anywhere.

### macOS

- **Not recommended on computers without active cooling** (fanless laptops such as the MacBook Air). Folding@home keeps the CPU near its thermal limit; EcoFold's CPU budget and thermal guard reduce the heat but do not make it safe for long runs. See [docs/MACOS_TELEMETRY.md](docs/MACOS_TELEMETRY.md#thermal-guard).
- The battery-less desktop fixture used for testing is synthetic; a real Mac Studio dump is not yet available.
- How EcoFold tells AC power from battery, and the rest of the macOS measurements, are in [docs/MACOS_TELEMETRY.md](docs/MACOS_TELEMETRY.md#electrical-state-model).

## Reporting a problem

Open an issue with the [bug report form](https://github.com/Stellexd/ecofold/issues/new?template=bug_report.yml). It asks for your distribution, GPU and driver, and for the logs, which you can get with:

```bash
journalctl -u ecofold-daemon -u fah-client -b --no-pager -o cat | tail -n 200
```

`-o cat` leaves out your hostname. The logs still hold process names (games, apps on your pause list), so read them before you paste them.

## License

EcoFold is free software released under the [GNU General Public License v3.0](LICENSE) (GPL-3.0-only). You may redistribute and modify it under those terms; derivative works must be distributed under the same license.
