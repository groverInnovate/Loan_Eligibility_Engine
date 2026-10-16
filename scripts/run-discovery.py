#!/usr/bin/env python3
"""Execute discovery locally and print only the final product result."""
import json
from pathlib import Path
import subprocess
import sys

root = Path(__file__).resolve().parent.parent
workflow_id = sys.argv[1] if len(sys.argv) > 1 else "clickpeIciciDiscovery"
process = subprocess.run(["docker", "compose", "exec", "-T", "-e", "N8N_RUNNERS_BROKER_PORT=5680",
                          "n8n", "n8n", "execute", "--id=" + workflow_id, "--rawOutput"],
                         cwd=root, capture_output=True, text=True, timeout=180)
decoder = json.JSONDecoder()
for offset, char in enumerate(process.stdout):
    if char != "{":
        continue
    try:
        result, _ = decoder.raw_decode(process.stdout[offset:])
    except json.JSONDecodeError:
        continue
    if not isinstance(result, dict) or "data" not in result:
        continue
    data = result["data"].get("resultData", {})
    if data.get("error"):
        sys.exit("Discovery failed: " + data["error"].get("message", "workflow error"))
    runs = data.get("runData", {}).get("Save Product", [])
    if runs:
        print(json.dumps(runs[-1]["data"]["main"][0][0]["json"]))
        sys.exit(process.returncode)
sys.exit("Discovery did not finish; inspect the execution in n8n.")
