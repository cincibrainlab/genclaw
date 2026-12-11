# PHI Mode

PHI Mode runs LLM inference locally on your machine via [Ollama](https://ollama.com) instead of sending requests to cloud providers. Local inference; tool/network controls are separate. Mode selection does not restrict tool egress, authenticate senders, or approve PHI use.

**PHI chat admission is disabled:** the shared routing process cannot provide separate PHI/public processes and state. A separate restricted processor, exact approved service peers, trusted sender/workspace authorization with revocation, and a non-sensitive output connector require site implementation and synthetic Linux verification. Standalone local inference remains available for non-sensitive inputs; it is not PHI-ready.

## Requirements

- **Ollama** installed from <https://ollama.com>
- One of the following hardware configurations:
  - **macOS ARM64 (Apple Silicon)** with 16GB+ unified RAM
  - **Linux or Windows with NVIDIA GPU** and 6GB+ VRAM
  - **CPU-only** with 6GB+ RAM (any OS; 6GB baseline, 8GB+ recommended)
- **Models:** Qwen 3.5 family (2B, 4B, or 9B parameters)

## Quick Start

```bash
# Install Ollama first: https://ollama.com
sciclaw modes phi-setup    # detect hardware, pull model, verify
sciclaw modes status       # confirm PHI mode is active
```

That is it. The setup command detects your hardware, selects an appropriate model, pulls it, runs a warmup check, and switches to PHI mode.

## Chat admission is temporarily unavailable

Admission checks the effective target: PHI route/workspace targets are denied;
unspecified targets inherit the configured default, while explicit cloud
targets keep cloud admission, including routed background jobs. There is no
global PHI master lock. Preexisting heartbeat and cron execution paths are not
covered by a universal denial guarantee; this checkpoint does not repair or
certify those paths. Do not route patient
material to chat or switch a sensitive workspace to cloud to bypass the denial.

For non-sensitive standalone CLI experiments, configure the local backend and
use `sciclaw agent -m "Summarize this synthetic example"`. This is local inference,
not an approved PHI environment. Tools may still use the network.

## CLI Commands

### `sciclaw modes status`

Show the current mode, backend, model, and hardware summary.

### `sciclaw modes set cloud`

Switch back to cloud mode. Your PHI configuration is preserved for next time.

### `sciclaw modes set vm`

Switch to VM mode (for users running gateway/runtime in a managed VM instead of host or PHI local mode).

### `sciclaw modes set phi`

Switch to PHI mode. If PHI mode has not been configured yet, this runs the setup flow automatically.

### `sciclaw modes phi-setup`

Interactive setup flow:

1. Detect hardware (OS, CPU architecture, RAM, GPU vendor, VRAM).
2. Match a hardware profile.
3. Select the default model for your profile and preset.
4. Pull the model via Ollama.
5. Run a warmup inference to verify the model loads correctly.
6. Persist configuration and activate PHI mode.

### `sciclaw modes phi-status`

Show detailed backend health and model readiness, including whether Ollama is running, which model is loaded, and current resource usage.

### `sciclaw modes phi-eval`

Run a local-only quality check against the configured PHI backend/model. This exercises three things that matter for local use:

1. plain text response
2. strict JSON response
3. tool-call round trip

Use it after switching models, after an Ollama upgrade, or for non-sensitive standalone evaluation:

```bash
sciclaw modes phi-eval
sciclaw modes phi-eval --json
```

In the app, the same check is available from the **PHI Mode** tab with **`e`**.

## Hardware Profiles

The setup command matches your hardware to one of these profiles and selects a default model using the **balanced** preset:

| Profile | OS | GPU | RAM / VRAM | Default Model (balanced) |
|---|---|---|---|---|
| Apple Silicon 16GB+ | macOS arm64 | Apple | 16GB+ RAM | qwen3.5:4b |
| NVIDIA 12GB+ | Linux / Windows | NVIDIA | 12GB+ VRAM | qwen3.5:4b |
| NVIDIA 6-11GB | Linux / Windows | NVIDIA | 6-11GB VRAM | qwen3.5:4b |
| CPU-only 16GB+ | Any | None | 16GB+ RAM | qwen3.5:4b |
| CPU-only <16GB | Any | None | 6-15GB RAM | qwen3.5:2b |

CPU-only local mode is supported, but it should usually be treated as the slower fallback lane for lighter non-sensitive work rather than the same interactive experience you get on Apple Silicon or GPU-backed machines.

## Presets

Presets control the trade-off between speed and output quality:

| Preset | Model | Notes |
|---|---|---|
| speed | qwen3.5:2b | Fastest responses, lower quality |
| balanced | qwen3.5:4b | Default. Good balance of speed and quality |
| quality | qwen3.5:9b | Best output quality, requires more RAM/VRAM |

The **balanced** preset is used by default. You can change the preset during setup or by editing the config directly.

## Configuration

After setup, the following fields are written to your sciclaw config file:

```json
{
  "agents": {
    "defaults": {
      "mode": "phi",
      "local_backend": "ollama",
      "local_model": "qwen3.5:4b",
      "local_preset": "balanced"
    }
  }
}
```

These values can also be set via environment variables:

| Config Field | Environment Variable |
|---|---|
| `mode` | `PICOCLAW_AGENTS_DEFAULTS_MODE` |
| `local_backend` | `PICOCLAW_AGENTS_DEFAULTS_LOCAL_BACKEND` |
| `local_model` | `PICOCLAW_AGENTS_DEFAULTS_LOCAL_MODEL` |
| `local_preset` | `PICOCLAW_AGENTS_DEFAULTS_LOCAL_PRESET` |

Environment variables take precedence over config file values.

## Switching Between Modes

For non-sensitive work only, switching back to cloud mode selects a cloud provider; it does not migrate PHI safely:

```bash
sciclaw modes set cloud
```

Your PHI configuration (backend, model, preset) is preserved. When you switch back to PHI mode later, there is no need to re-run setup or re-pull the model:

```bash
sciclaw modes set phi
```

### Per-route/workspace PHI selection

Neither setting enables PHI chat. PHI-target admission is denied, but a global
PHI default is not a universal gateway lock: explicit cloud mappings can still
select cloud admission in resolver/pool and background/default job paths. There
is no global PHI mode or cross-route master lock. Admission checks the effective
route/workspace target; an unspecified target inherits the configured default.
Standalone local inference remains available
only for non-sensitive experiments. Cloud mode is not a safe fallback for PHI.

## Troubleshooting

### "ollama is not installed"

Install Ollama from <https://ollama.com>. After installing, run `sciclaw modes phi-setup` again.

### "ollama is installed but not running"

Start the Ollama service:

- **macOS:** Open the Ollama application from your Applications folder.
- **Linux:** Run `systemctl start ollama` (or `ollama serve` if not using systemd).

### Room set to PHI but still not responding

PHI chat admission is disabled intentionally. A healthy Ollama backend, model
installation or routing reload cannot remove this denial. Operators need the
separate processing boundary and trusted access/output integration described in
`deploy/processing/README.md`; do not troubleshoot it by sending sensitive data
to a public room. Backend health checks apply only to non-sensitive standalone use.

### Slow first response

The first inference after starting Ollama (or after the model has been unloaded from memory) requires loading the model weights. This can take 10-30 seconds depending on model size and hardware. Subsequent responses are significantly faster.

### Tool calling quality

Qwen 3.5 models support tool calling, but quality may vary compared to cloud models. If you find tool use unreliable for a particular task, use cloud only for a separate non-sensitive session:

```bash
sciclaw modes set cloud
```

## MLX Support

MLX backend support for Apple Silicon is planned. When implemented, MLX will be the preferred backend on macOS ARM64 systems, offering better performance through Apple's native ML framework. For now, Ollama is used on all platforms.
