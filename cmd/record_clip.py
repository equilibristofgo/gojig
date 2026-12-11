#!/usr/bin/env python3
"""
record_clip.py

Grabador automatizado "cero-manos" de clips de vídeo en 1080p usando VS Code Web y Playwright.
Soporta tanto los sandboxes de gojig como repositorios externos reales (p. ej. TwiN/gatus).

Uso:
  # Demos clásicas (Nivel 0/1/2) en sandbox 05:
  python3 cmd/record_clip.py --action discover --query "rate limiter" --output clip_discover.mp4
  python3 cmd/record_clip.py --action inspect --pkg "go.uber.org/ratelimit" --goal "take token" --output clip_inspect.mp4
  python3 cmd/record_clip.py --action relative --query "handle request" --target-type "APIGateway" --output clip_relative.mp4

  # Demos Parte 2 sobre un repositorio real (p. ej. TwiN/gatus):
  python3 cmd/record_clip.py --workspace /tmp/gatus --open-file watchdog/alerting.go \
    --action mine --output clip_gatus_mine.mp4
  python3 cmd/record_clip.py --workspace /tmp/gatus --open-file watchdog/alerting.go \
    --action baseline --output clip_gatus_baseline.mp4
  python3 cmd/record_clip.py --workspace /tmp/gatus --open-file alerting/provider/slack/slack.go \
    --action phase2 --output clip_gatus_phase2.mp4
"""

import argparse
import shlex
import shutil
import subprocess
import sys
import time
from pathlib import Path
from playwright.sync_api import sync_playwright

GOJIG_DIR = Path(__file__).resolve().parent.parent
GOJIG_BIN = GOJIG_DIR / "bin" / "gojig"
PORT = 8088
BASE_URL = f"http://127.0.0.1:{PORT}"


def wait_for_server(url: str, timeout: int = 15) -> bool:
    import urllib.request
    start = time.time()
    while time.time() - start < timeout:
        try:
            with urllib.request.urlopen(url, timeout=1) as resp:
                if resp.status == 200:
                    return True
        except Exception:
            time.sleep(0.5)
    return False


def type_slow(page, text: str, delay_ms: int = 35):
    for ch in text:
        page.keyboard.type(ch)
        time.sleep(delay_ms / 1000.0)


def run_command_palette(page, command_text: str):
    page.keyboard.press("Control+Shift+P")
    time.sleep(0.5)
    type_slow(page, command_text, delay_ms=25)
    time.sleep(0.5)
    page.keyboard.press("Enter")
    time.sleep(0.8)


def open_integrated_terminal(page):
    run_command_palette(page, "Terminal: Create New Terminal")
    time.sleep(2.0)


def run_in_terminal(page, cmd: str, wait_sec: float = 5.0):
    type_slow(page, cmd, delay_ms=25)
    time.sleep(0.4)
    page.keyboard.press("Enter")
    time.sleep(wait_sec)


def record_clip(
    action: str,
    workspace: str,
    open_file: str,
    query: str,
    pkg: str,
    goal: str,
    target_type: str,
    output_path: str,
    headless: bool = True,
):
    target_ws = Path(workspace).resolve() if workspace else GOJIG_DIR
    gojig_bin = str(GOJIG_BIN) if GOJIG_BIN.exists() else "gojig"

    # 1. Asegurar servidor web de VS Code activo
    server_proc = None
    if not wait_for_server(BASE_URL, timeout=1):
        print(f"🚀 Iniciando servidor VS Code Web en puerto {PORT} (workspace: {target_ws})...")
        server_cmd = [
            "code", "serve-web",
            "--port", str(PORT),
            "--host", "127.0.0.1",
            "--without-connection-token",
            "--accept-server-license-terms",
            "--default-folder", str(target_ws),
        ]
        server_proc = subprocess.Popen(server_cmd, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        if not wait_for_server(BASE_URL, timeout=20):
            if server_proc:
                server_proc.terminate()
            sys.exit(f"❌ Error: El servidor VS Code Web no respondió en {BASE_URL}")

    # 2. Configurar directorio temporal para el vídeo
    temp_video_dir = Path("/tmp/vscode_clips_raw")
    shutil.rmtree(temp_video_dir, ignore_errors=True)
    temp_video_dir.mkdir(parents=True, exist_ok=True)

    print(f"🎬 Iniciando grabación 1080p para acción '{action}' en {target_ws}...")

    with sync_playwright() as p:
        exe = "/usr/bin/chromium" if Path("/usr/bin/chromium").exists() else None
        browser = p.chromium.launch(
            headless=headless,
            executable_path=exe,
            args=[
                "--no-sandbox",
                "--disable-dev-shm-usage",
                "--window-size=1920,1080",
                "--start-maximized",
            ],
        )

        context = browser.new_context(
            viewport={"width": 1920, "height": 1080},
            record_video_dir=str(temp_video_dir),
            record_video_size={"width": 1920, "height": 1080},
        )

        page = context.new_page()
        target_url = f"{BASE_URL}?folder={target_ws}"
        page.goto(target_url, wait_until="networkidle", timeout=30000)
        time.sleep(3)

        # Abrir archivo representativo si se indicó (o gateway.go en gojig)
        file_to_open = open_file or ("gateway.go" if target_ws == GOJIG_DIR else "")
        if file_to_open:
            run_command_palette(page, "View: Quick Open")
            type_slow(page, file_to_open, delay_ms=25)
            time.sleep(0.6)
            page.keyboard.press("Enter")
            time.sleep(2.0)

        use_terminal = (target_ws != GOJIG_DIR) or action in ("mine", "baseline", "phase2")
        if use_terminal:
            open_integrated_terminal(page)
            ws_q = shlex.quote(str(target_ws))

            if action in ("relative", "phase2", "all"):
                r_query = query or "validate alert provider config"
                r_type = target_type or "AlertProvider"
                cmd = f"{shlex.quote(gojig_bin)} -workspace {ws_q} -relative {shlex.quote(r_query)} -target-type {shlex.quote(r_type)}"
                print(f"▶️ [Terminal] Nivel 0 (Relative): {cmd}")
                run_in_terminal(page, cmd, wait_sec=5.0)

            if action in ("discover", "all"):
                q = query or "structured logging"
                cmd = f"{shlex.quote(gojig_bin)} -workspace {ws_q} -discover {shlex.quote(q)}"
                print(f"▶️ [Terminal] Nivel 1 (Discover): {cmd}")
                run_in_terminal(page, cmd, wait_sec=5.0)

            if action in ("inspect", "phase2", "all"):
                p_val = pkg or "github.com/TwiN/logr"
                g_val = goal or "log error formatted"
                cmd = f"{shlex.quote(gojig_bin)} -workspace {ws_q} -inspect-pkg {shlex.quote(p_val)} -goal {shlex.quote(g_val)}"
                print(f"▶️ [Terminal] Nivel 2 (Inspect AST): {cmd}")
                run_in_terminal(page, cmd, wait_sec=6.0)

            if action in ("mine", "phase2"):
                cmd = f"{shlex.quote(gojig_bin)} -workspace {ws_q} -mine-conventions"
                print(f"▶️ [Terminal] Git Convention Mining: {cmd}")
                run_in_terminal(page, cmd, wait_sec=6.0)

            if action in ("baseline", "phase2"):
                cmd = f"{shlex.quote(gojig_bin)} -workspace {ws_q} -baseline-snapshot"
                print(f"▶️ [Terminal] Shrinking Baseline Snapshot: {cmd}")
                run_in_terminal(page, cmd, wait_sec=28.0)
        else:
            # Flujo clásico vía VS Code Tasks dentro de gojig
            if action in ("discover", "all"):
                print("▶️ Ejecutando Task: 'Go: Descubrir Librería Open Source'...")
                run_command_palette(page, "Tasks: Run Task")
                type_slow(page, "Go: Descubrir Librer", delay_ms=30)
                time.sleep(0.5)
                page.keyboard.press("Enter")
                time.sleep(0.8)
                type_slow(page, query or "rate limiter", delay_ms=45)
                time.sleep(0.6)
                page.keyboard.press("Enter")
                time.sleep(5)

            if action in ("inspect", "all"):
                print("▶️ Ejecutando Task: 'Go: Inspeccionar Paquete AST (Nivel 2)'...")
                run_command_palette(page, "Tasks: Run Task")
                type_slow(page, "Go: Inspeccionar Paquete", delay_ms=30)
                time.sleep(0.5)
                page.keyboard.press("Enter")
                time.sleep(0.8)
                type_slow(page, pkg or "go.uber.org/ratelimit", delay_ms=40)
                time.sleep(0.5)
                page.keyboard.press("Enter")
                time.sleep(0.8)
                type_slow(page, goal or "take token rate limit", delay_ms=40)
                time.sleep(0.5)
                page.keyboard.press("Enter")
                time.sleep(6)

            if action in ("relative", "all"):
                print("▶️ Ejecutando Task: 'Go: Búsqueda Relativa en Workspace'...")
                run_command_palette(page, "Tasks: Run Task")
                type_slow(page, "Go: Búsqueda Relativa", delay_ms=30)
                time.sleep(0.5)
                page.keyboard.press("Enter")
                time.sleep(0.8)
                type_slow(page, query or "handle request rate limit", delay_ms=40)
                time.sleep(0.5)
                page.keyboard.press("Enter")
                time.sleep(0.8)
                type_slow(page, target_type or "APIGateway", delay_ms=40)
                time.sleep(0.5)
                page.keyboard.press("Enter")
                time.sleep(5)

        time.sleep(2)
        page.close()
        context.close()
        browser.close()

    # 3. Detener servidor si lo levantamos nosotros
    if server_proc:
        server_proc.terminate()

    # 4. Convertir webm a mp4 si corresponde
    recorded_files = list(temp_video_dir.glob("*.webm"))
    if not recorded_files:
        sys.exit("❌ Error: No se generó ningún archivo de vídeo.")

    raw_video = recorded_files[0]
    out_path = Path(output_path).resolve()
    out_path.parent.mkdir(parents=True, exist_ok=True)

    if out_path.suffix.lower() == ".mp4":
        print(f"🔄 Convirtiendo a MP4 con ffmpeg ({out_path.name})...")
        ffmpeg_cmd = [
            "ffmpeg", "-y", "-i", str(raw_video),
            "-c:v", "libx264", "-pix_fmt", "yuv420p",
            "-preset", "fast", str(out_path),
        ]
        subprocess.run(ffmpeg_cmd, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=True)
    else:
        shutil.move(str(raw_video), str(out_path))

    shutil.rmtree(temp_video_dir, ignore_errors=True)
    print(f"🎉 ¡Clip grabado con éxito en: {out_path} ({out_path.stat().st_size // 1024} KB)!")


def main():
    parser = argparse.ArgumentParser(description="Grabador automatizado de clips de vídeo en VS Code Web")
    parser.add_argument(
        "--action",
        choices=["discover", "inspect", "relative", "mine", "baseline", "phase2", "all"],
        default="all",
        help="Acción específica a grabar en el clip",
    )
    parser.add_argument("--workspace", default="", help="Ruta del workspace a abrir (por defecto gojig; ej. /tmp/gatus)")
    parser.add_argument("--open-file", default="", help="Archivo inicial a abrir en el editor (ej. watchdog/alerting.go)")
    parser.add_argument("--query", default="", help="Query para búsqueda (discover o relative)")
    parser.add_argument("--pkg", default="", help="Ruta de paquete para inspect")
    parser.add_argument("--goal", default="", help="Capacidad a buscar en el paquete para inspect")
    parser.add_argument("--target-type", default="", help="Tipo Go para acotar la búsqueda relativa")
    parser.add_argument("--output", default="clip_demo.mp4", help="Ruta de salida del vídeo (.mp4 o .webm)")
    parser.add_argument("--no-headless", action="store_true", help="Mostrar ventana de Chromium durante la grabación")

    args = parser.parse_args()
    record_clip(
        action=args.action,
        workspace=args.workspace,
        open_file=args.open_file,
        query=args.query,
        pkg=args.pkg,
        goal=args.goal,
        target_type=args.target_type,
        output_path=args.output,
        headless=not args.no_headless,
    )


if __name__ == "__main__":
    main()
