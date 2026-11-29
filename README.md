# 🌱 EcoFold

Smart GPU power limiter and game-aware scheduler for **Folding@home**. Donate compute without losing FPS or roasting your GPU.

## Architecture
- **`cmd/ecofold-daemon`**: Privileged background service managing GPU TDP via NVML and container/FAH state.
- **`cmd/ecofold-gui`**: Lightweight cross-platform system tray interface.

See [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md), [docs/GPU_PROVIDER.md](docs/GPU_PROVIDER.md), [docs/MACOS_TELEMETRY.md](docs/MACOS_TELEMETRY.md), and [docs/ROADMAP.md](docs/ROADMAP.md) for details.

## Install on Linux (preview)

For x86_64 PCs with an NVIDIA GPU, its driver loaded and systemd (tested on CachyOS). The `ecofold-setup` installer carries the daemon and the GUI, downloads the official Folding@home client (its SHA-256 is pinned in the installer), sets it to fold on the GPU only and starts everything at boot.

```bash
curl -fsSL https://raw.githubusercontent.com/Stellexd/ecofold/v0.1.0-preview.1/install.sh | bash
```

The script downloads `ecofold-setup` from the [v0.1.0-preview.1 release](https://github.com/Stellexd/ecofold/releases/tag/v0.1.0-preview.1), checks its SHA-256 and runs it; the installer asks for your sudo password once. To do it by hand instead, download `ecofold-setup` from the release and run:

```bash
chmod +x ecofold-setup
./ecofold-setup
```

Folding@home needs an internet connection: it downloads each work unit and uploads the result (roughly hundreds of MB a day on a fast GPU). Keep that in mind on a metered connection.

Restart the computer when it finishes. Remove it with `./ecofold-setup -uninstall`. To build the installer yourself on Linux, run `make dist`; the file is written to `bin/ecofold-setup`. Details are in [docs/DECISIONES.md](docs/DECISIONES.md) (D1–D6).

## Power-state detection

On macOS, AC presence is derived from `AppleSmartBattery.ExternalConnected` when the key is present. Only when that key is absent does EcoFold fall back to `AppleSmartBattery.PowerDistribution.IPDInputPower > 0`. `IsCharging` is never used as the AC signal because it becomes `false` at full charge or during optimized-charge hold.

## Known limitations

### Linux preview (v0.1.0-preview.1)

- **Tested on one setup only:** CachyOS with an RTX 5060 (driver 620.x), KDE Plasma on Wayland. Other distributions, desktops and GPUs should work but have not been tried. Reports are welcome; see [Reporting a problem](#reporting-a-problem).
- **NVIDIA only, x86_64 only.** AMD and Intel GPUs are not supported. The installer stops if the NVIDIA driver is not loaded.
- **GNOME shows no tray icon** without the [AppIndicator extension](https://extensions.gnome.org/extension/615/appindicator-support/). EcoFold keeps working in the background. Open the window from the application menu.
- **Laptops with hybrid graphics (Optimus):** the driver often refuses power limit changes on laptop GPUs. Folding and game detection still work, but the eco limit may not apply.
- **Several NVIDIA GPUs:** Folding@home folds on all of them, but EcoFold controls the power limit of the first one only (device 0).
- **Game detection thresholds are not calibrated yet** (45 % GPU, 25 % with 1500 MiB of VRAM). A game or app may pause folding when it should not, or may not pause it. The pause list in the window covers apps that must always stop folding.
- **An existing Folding@home is reconfigured.** If FAH is already installed or running (Docker included), the installer keeps it, but it sets it to GPU only with 0 CPUs and starts folding. CPU folding you had set up stops.
- **Root is needed** for the daemon. NVML only lets root change the power limit. The GUI runs as your user. When the daemon stops, it restores the default power limit (`ExecStopPost`).
- **Uses internet:** Folding@home downloads work units and uploads results, roughly hundreds of MB a day on a fast GPU.
- **No accounts and no telemetry yet.** EcoFold sends nothing anywhere. The "Sign in" option in the installer is a placeholder.

### macOS

- **Not recommended on computers without active cooling** (fanless laptops such as the MacBook Air). Folding@home keeps the CPU near its thermal limit; EcoFold's CPU budget and thermal guard reduce the heat but do not make it safe for long runs. See [docs/MACOS_TELEMETRY.md](docs/MACOS_TELEMETRY.md#thermal-guard).
- The battery-less desktop fixture used for testing is synthetic; a real Mac Studio dump is not yet available.

## Reporting a problem

Open an issue with the [bug report form](https://github.com/Stellexd/ecofold/issues/new?template=bug_report.yml). It asks for your distribution, GPU and driver, and for the logs, which you can get with:

```bash
journalctl -u ecofold-daemon -u fah-client -b --no-pager -o cat | tail -n 200
```

`-o cat` leaves out your hostname. The logs still hold process names (games, apps on your pause list), so read them before you paste them.

## License

EcoFold is free software released under the [GNU General Public License v3.0](LICENSE) (GPL-3.0-only). You may redistribute and modify it under those terms; derivative works must be distributed under the same license.
