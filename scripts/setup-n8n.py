#!/usr/bin/env python3
"""Import and publish local workflows and encrypted credentials through n8n CLI."""
import json
from pathlib import Path
import secrets
import subprocess
import sys

root = Path(__file__).resolve().parent.parent
env_file = root / ".env"
settings = dict(line.split("=", 1) for line in env_file.read_text().splitlines()
                if "=" in line and not line.startswith("#"))
if not settings.get("RELAY_WEBHOOK_TOKEN"):
    settings["RELAY_WEBHOOK_TOKEN"] = secrets.token_hex(32)
    with env_file.open("a") as output:
        output.write("\nRELAY_WEBHOOK_TOKEN=" + settings["RELAY_WEBHOOK_TOKEN"] + "\n")

credentials = [
    {"id": "clickpeAppPostgres", "name": "Clickpe application PostgreSQL", "type": "postgres",
     "data": {"host": settings.get("APP_DB_HOST","postgres"), "port": 5432, "database": "clickpe", "user": "clickpe_app",
              "password": settings["APP_DB_PASSWORD"], "ssl": settings.get("APP_DB_SSL","disable"), "allowUnauthorizedCerts": False, "maxConnections": 3}},
    {"id": "clickpeWebhookAuth", "name": "Clickpe ingestion webhook", "type": "httpHeaderAuth",
     "data": {"name": "X-Clickpe-Token", "value": settings["RELAY_WEBHOOK_TOKEN"]}},
]

if settings.get("AI_GATEWAY_API_KEY"):
    credentials.append({"id":"clickpeAiGateway","name":"Clickpe AI Gateway","type":"httpHeaderAuth",
                        "data":{"name":"Authorization","value":"Bearer " + settings["AI_GATEWAY_API_KEY"]}})

if settings.get("AWS_ACCESS_KEY_ID") and settings.get("AWS_SECRET_ACCESS_KEY"):
    credentials.append({"id":"clickpeAws","name":"Clickpe AWS","type":"aws",
                        "data":{"region":settings.get("AWS_REGION","ap-southeast-2"),"accessKeyId":settings["AWS_ACCESS_KEY_ID"],
                                "secretAccessKey":settings["AWS_SECRET_ACCESS_KEY"],"temporaryCredentials":bool(settings.get("AWS_SESSION_TOKEN")),
                                "sessionToken":settings.get("AWS_SESSION_TOKEN","")}})

def n8n(*args, payload=None):
    subprocess.run(["docker", "compose", "exec", "-T", "n8n", "n8n", *args],
                   input=payload, cwd=root, check=True)

n8n("import:credentials", "--input=/dev/stdin", payload=json.dumps(credentials).encode())
workflows = [root / name for name in sys.argv[1:]] or sorted((root / "n8n/workflows").glob("*.json"))
for path in workflows:
    workflow = json.loads(path.read_text())
    n8n("import:workflow", "--input=/dev/stdin", payload=path.read_bytes())
    if workflow["id"] == "clickpeSourceInterpretation" and not settings.get("AI_GATEWAY_API_KEY"):
        print("Source interpretation imported but not published: configure AI_GATEWAY_API_KEY.")
        continue
    if workflow["id"] == "clickpeNotificationSend" and not (settings.get("AWS_ACCESS_KEY_ID") and settings.get("AWS_SECRET_ACCESS_KEY")):
        print("SES sender imported but not published: configure AWS credentials.")
        continue
    n8n("publish:workflow", "--id=" + workflow["id"])
subprocess.run(["docker", "compose", "restart", "n8n"], cwd=root, check=True)
print("Workflows published. Wait for n8n readiness before calling their webhooks.")
