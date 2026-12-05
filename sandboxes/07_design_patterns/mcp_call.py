#!/usr/bin/env python3
"""
MCP Client Harness for auditing -human -> go-clef-agent (-serve-mcp) interactions.
Logs every JSON-RPC request, response, duration, and agent stderr to <workspace>/mcp_calls.jsonl.
"""
import argparse
import json
import os
import subprocess
import sys
import time
from datetime import datetime, timezone


def main():
    default_bin = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", "bin", "gojig"))
    parser = argparse.ArgumentParser(description="Call a gojig MCP tool and log evidence")
    parser.add_argument("--workspace", required=True, help="Target Go workspace directory")
    parser.add_argument("--tool", required=True, help="MCP tool name (e.g. implement_go_feature, go_add_style_rule, go_verify_and_autofix)")
    parser.add_argument("--args", default="{}", help="JSON string of tool arguments")
    parser.add_argument("--step", default="", help="Human-readable step label for evidence log")
    parser.add_argument("--bin", default=default_bin, help="Path to gojig binary")
    parser.add_argument("--timeout", type=int, default=300, help="Timeout in seconds")
    args = parser.parse_args()

    ws = os.path.abspath(args.workspace)
    tool_args = json.loads(args.args)
    trace_file = os.path.join(ws, "agent_trace.jsonl")
    log_file = os.path.join(ws, "mcp_calls.jsonl")

    env = os.environ.copy()
    gopath_bin = subprocess.check_output(["go", "env", "GOPATH"], text=True).strip()
    env["PATH"] = f"{env.get('PATH', '')}:{os.path.join(gopath_bin, 'bin')}"

    init_req = {
        "jsonrpc": "2.0",
        "id": 1,
        "method": "initialize",
        "params": {
            "protocolVersion": "2024-11-05",
            "capabilities": {},
            "clientInfo": {"name": "human-architect-mcp-client", "version": "1.0.0"},
        },
    }
    call_req = {
        "jsonrpc": "2.0",
        "id": 2,
        "method": "tools/call",
        "params": {
            "name": args.tool,
            "arguments": tool_args,
            "_meta": {"progressToken": f"tok-{int(time.time())}"},
        },
    }

    payload = json.dumps(init_req) + "\n" + json.dumps(call_req) + "\n"
    started = time.time()
    proc = subprocess.run(
        [args.bin, "-serve-mcp", "-workspace", ws, "-trace-file", trace_file],
        input=payload,
        text=True,
        capture_output=True,
        env=env,
        timeout=args.timeout,
    )
    elapsed = round(time.time() - started, 2)

    responses = []
    progress_events = []
    for line in proc.stdout.splitlines():
        line = line.strip()
        if not line:
            continue
        try:
            msg = json.loads(line)
        except json.JSONDecodeError:
            continue
        if msg.get("method") in ("notifications/progress", "$/progress"):
            if msg.get("method") == "notifications/progress":
                progress_events.append(msg.get("params", {}))
        else:
            responses.append(msg)

    telemetry_block = ""
    marker = "TELEMETRY & TOKEN CONSUMPTION REPORT"
    if marker in proc.stderr:
        idx = proc.stderr.find(marker)
        telemetry_block = proc.stderr[max(0, idx - 65):].strip()

    tool_resp = next((r for r in responses if r.get("id") == 2), None)
    record = {
        "timestamp": datetime.now(timezone.utc).isoformat(),
        "step": args.step,
        "workspace": ws,
        "duration_sec": elapsed,
        "exit_code": proc.returncode,
        "request": call_req,
        "progress_events": progress_events,
        "response": tool_resp,
        "telemetry": telemetry_block,
    }

    with open(log_file, "a", encoding="utf-8") as f:
        f.write(json.dumps(record, ensure_ascii=False) + "\n")

    print(f"=== MCP CALL [{args.step or args.tool}] ({elapsed}s, exit={proc.returncode}) ===")
    if telemetry_block:
        print(telemetry_block)
    if tool_resp:
        res = tool_resp.get("result", {})
        is_err = res.get("isError", False)
        for c in res.get("content", []):
            print(c.get("text", ""))
        if is_err:
            print("--- STDERR (tail) ---")
            print("\n".join(proc.stderr.splitlines()[-30:]))
            sys.exit(1)
    else:
        print("NO TOOL RESPONSE RECEIVED")
        print("--- STDOUT ---")
        print(proc.stdout[-2000:])
        print("--- STDERR (tail) ---")
        print("\n".join(proc.stderr.splitlines()[-40:]))
        sys.exit(1)


if __name__ == "__main__":
    main()

