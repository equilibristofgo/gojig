#!/usr/bin/env python3
"""
record_clip.py

Grabador automatizado "cero-manos" de clips de vídeo en 1080p usando VS Code Web y Playwright.
Diseñado para ser invocado por scripts externos o pipelines de generación de vídeo.

Uso:
  python3 cmd/record_clip.py --action discover --query "rate limiter" --output clip_discover.mp4
  python3 cmd/record_clip.py --action inspect --pkg "go.uber.org/ratelimit" --goal "take token" --output clip_inspect.mp4
  python3 cmd/record_clip.py --action relative --query "handle request" --target-type "APIGateway" --output clip_relative.mp4
  python3 cmd/record_clip.py --action all --output full_demo.mp4
"""

import argparse
import os
import shutil
import subprocess
import sys
import time
from pathlib import Path
from playwright.sync_api import sync_playwright

WORKSPACE_DIR = Path(__file__).resolve().parent.parent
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


def type_slow(page, text: str, delay_ms: int = 40):
    for ch in text:
        page.keyboard.type(ch)
        time.sleep(delay_ms / 1000.0)


def run_command_palette(page, command_text: str):
    page.keyboard.press("Control+Shift+P")
    time.sleep(0.5)
    type_slow(page, command_text, delay_ms=30)
    time.sleep(0.5)
    page.keyboard.press("Enter")
    time.sleep(0.8)


def record_clip(action: str, query: str, pkg: str, goal: str, target_type: str, output_path: str, headless: bool = True):
    # 1. Asegurar servidor web de VS Code activo
    server_proc = None
    if not wait_for_server(BASE_URL, timeout=1):
        print(f"🚀 Iniciando servidor VS Code Web en puerto {PORT}...")
        server_cmd = [
            "code", "serve-web",
            "--port", str(PORT),
            "--host", "127.0.0.1",
            "--without-connection-token",
            "--accept-server-license-terms",
            "--default-folder", str(WORKSPACE_DIR)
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

    print(f"🎬 Iniciando grabación de clip para acción: '{action}'...")

    with sync_playwright() as p:
        browser = p.chromium.launch(
            headless=headless,
            args=[
                "--no-sandbox",
                "--disable-dev-shm-usage",
                "--window-size=1920,1080",
                "--start-maximized"
            ]
        )

        context = browser.new_context(
            viewport={"width": 1920, "height": 1080},
            record_video_dir=str(temp_video_dir),
            record_video_size={"width": 1920, "height": 1080}
        )

        page = context.new_page()

        # Abrir VS Code Web apuntando al fichero del sandbox
        target_file = WORKSPACE_DIR / "sandboxes/05_discovery_and_relative/gateway.go"
        target_url = f"{BASE_URL}?folder={WORKSPACE_DIR}"
        page.goto(target_url, wait_until="networkidle", timeout=30000)
        time.sleep(3)  # Dejar que cargue el workbench

        # Abrir archivo gateway.go si existe
        run_command_palette(page, "View: Quick Open")
        type_slow(page, "gateway.go", delay_ms=30)
        time.sleep(0.5)
        page.keyboard.press("Enter")
        time.sleep(2)

        # Ejecutar la acción solicitada
        if action in ("discover", "all"):
            print("▶️ Ejecutando Task: 'Go: Descubrir Librería Open Source'...")
            run_command_palette(page, "Tasks: Run Task")
            type_slow(page, "Go: Descubrir Librer", delay_ms=30)
            time.sleep(0.5)
            page.keyboard.press("Enter")
            time.sleep(0.8)
            # Prompt de búsqueda
            q = query if query else "rate limiter"
            type_slow(page, q, delay_ms=45)
            time.sleep(0.6)
            page.keyboard.press("Enter")
            time.sleep(5)  # Tiempo para ver los resultados en el terminal

        if action in ("inspect", "all"):
            print("▶️ Ejecutando Task: 'Go: Inspeccionar Paquete AST (Nivel 2)'...")
            run_command_palette(page, "Tasks: Run Task")
            type_slow(page, "Go: Inspeccionar Paquete", delay_ms=30)
            time.sleep(0.5)
            page.keyboard.press("Enter")
            time.sleep(0.8)
            # Prompt 1: paquete
            p_val = pkg if pkg else "go.uber.org/ratelimit"
            type_slow(page, p_val, delay_ms=40)
            time.sleep(0.5)
            page.keyboard.press("Enter")
            time.sleep(0.8)
            # Prompt 2: goal
            g_val = goal if goal else "take token rate limit"
            type_slow(page, g_val, delay_ms=40)
            time.sleep(0.5)
            page.keyboard.press("Enter")
            time.sleep(6)  # Tiempo para ver los stubs de AST

        if action in ("relative", "all"):
            print("▶️ Ejecutando Task: 'Go: Búsqueda Relativa en Workspace'...")
            run_command_palette(page, "Tasks: Run Task")
            type_slow(page, "Go: Búsqueda Relativa", delay_ms=30)
            time.sleep(0.5)
            page.keyboard.press("Enter")
            time.sleep(0.8)
            # Prompt 1: consulta
            r_query = query if query else "handle request rate limit"
            type_slow(page, r_query, delay_ms=40)
            time.sleep(0.5)
            page.keyboard.press("Enter")
            time.sleep(0.8)
            # Prompt 2: tipo
            r_type = target_type if target_type else "APIGateway"
            type_slow(page, r_type, delay_ms=40)
            time.sleep(0.5)
            page.keyboard.press("Enter")
            time.sleep(5)  # Tiempo para ver el resultado relativo

        time.sleep(2)
        page.close()
        context.close()
        browser.close()

    # 3. Detener servidor si lo levantamos nosotros
    if server_proc:
        server_proc.terminate()

    # 4. Localizar el archivo webm grabado por Playwright y convertir a mp4 si es necesario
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
            "-preset", "fast", str(out_path)
        ]
        subprocess.run(ffmpeg_cmd, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=True)
    else:
        shutil.move(str(raw_video), str(out_path))

    shutil.rmtree(temp_video_dir, ignore_errors=True)
    print(f"🎉 ¡Clip grabado con éxito en: {out_path} ({out_path.stat().st_size // 1024} KB)!")


def main():
    parser = argparse.ArgumentParser(description="Grabador automatizado de clips de vídeo en VS Code Web")
    parser.add_argument("--action", choices=["discover", "inspect", "relative", "all"], default="all",
                        help="Acción específica a grabar en el clip")
    parser.add_argument("--query", default="", help="Query para búsqueda (discover o relative)")
    parser.add_argument("--pkg", default="", help="Ruta de paquete para inspect")
    parser.add_argument("--goal", default="", help="Capacidad a buscar en el paquete para inspect")
    parser.add_argument("--target-type", default="", help="Tipo Go para acotar la búsqueda relativa")
    parser.add_argument("--output", default="clip_demo.mp4", help="Ruta de salida del vídeo (.mp4 o .webm)")
    parser.add_argument("--no-headless", action="store_true", help="Mostrar ventana de Chromium durante la grabación")

    args = parser.parse_args()
    record_clip(
        action=args.action,
        query=args.query,
        pkg=args.pkg,
        goal=args.goal,
        target_type=args.target_type,
        output_path=args.output,
        headless=not args.no_headless
    )


if __name__ == "__main__":
    main()

