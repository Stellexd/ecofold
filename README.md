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

- **Not recommended on computers without active cooling** (fanless laptops such as the MacBook Air). Folding@home keeps the CPU near its thermal limit; EcoFold's CPU budget and thermal guard reduce the heat but do not make it safe for long runs. See [docs/MACOS_TELEMETRY.md](docs/MACOS_TELEMETRY.md#thermal-guard).
- The battery-less desktop fixture used for testing is synthetic; a real Mac Studio dump is not yet available.

## License

EcoFold is free software released under the [GNU General Public License v3.0](LICENSE) (GPL-3.0-only). You may redistribute and modify it under those terms; derivative works must be distributed under the same license.
