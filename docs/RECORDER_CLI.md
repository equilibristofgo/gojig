# 🎬 Automated Demo Clip Recorder (VS Code Web + Playwright)

This utility automates and records **1080p demo clips** (`.mp4` or `.webm`) by driving **VS Code Web** headlessly via Playwright.

---

## 🛠️ Prerequisites

* **VS Code CLI**: `code serve-web`
* **Playwright + Chromium**: `playwright` with headless video recording enabled
* **FFmpeg**: automatic conversion and H.264 `.mp4` compression

---

## 🚀 Usage

```bash
python3 ./cmd/record_clip.py [OPTIONS]
```

### 1. Record Library Discovery Clip (Level 1)
```bash
python3 ./cmd/record_clip.py \
  --action discover \
  --query "rate limiter" \
  --output ./clip_discover.mp4
```

### 2. Record Surgical AST Inspection Clip (Level 2)
```bash
python3 ./cmd/record_clip.py \
  --action inspect \
  --pkg "go.uber.org/ratelimit" \
  --goal "take token rate limit" \
  --output ./clip_inspect.mp4
```

### 3. Record Workspace Relative Search Clip
```bash
python3 ./cmd/record_clip.py \
  --action relative \
  --query "handle request" \
  --target-type "APIGateway" \
  --output ./clip_relative.mp4
```

### 4. Record All 3 Phases in One Clip
```bash
python3 ./cmd/record_clip.py \
  --action all \
  --output ./demo_full_1080p.mp4
```

### 5. Record Phase 2 Legacy Repo Demos (`TwiN/gatus`: 3-Level Search + Git Mining + Shrinking Baseline)
```bash
python3 ./cmd/record_clip.py \
  --workspace /tmp/gatus \
  --open-file watchdog/alerting.go \
  --action phase2 \
  --output ./clip_gatus_phase2.mp4
```

---

## ⚙️ CLI Options

| Option | Values | Default | Description |
| :--- | :--- | :--- | :--- |
| `--action` | `discover`, `inspect`, `relative`, `mine`, `baseline`, `phase2`, `all` | `all` | Demo workflow to record |
| `--workspace` | Directory path (e.g. `/tmp/gatus`) | `gojig` root | Target Go repository to open in VS Code Web |
| `--open-file` | Relative file path (e.g. `watchdog/alerting.go`) | `gateway.go` | Initial file opened in the editor before running commands |
| `--query` | String (e.g. `"jwt"`) | `""` | Query for Level 1 discovery or relative search |
| `--pkg` | Go import path (e.g. `"go.uber.org/ratelimit"`) | `""` | External package to inspect at Level 2 |
| `--goal` | String (e.g. `"take token"`) | `""` | Capability or function to locate in the package |
| `--target-type` | Go type name (e.g. `"APIGateway"`) | `""` | Type used to scope relative workspace search |
| `--output` | `.mp4` or `.webm` path | `clip_demo.mp4` | Output video file path |
| `--no-headless` | Boolean flag | `False` | Open a visible Chromium window while recording |
