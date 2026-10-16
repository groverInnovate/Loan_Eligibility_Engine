# Local ingestion receipt

```sh
python3 scripts/local-go.py run ./cmd/clickpe migrate
python3 scripts/setup-n8n.py
python3 scripts/local-go.py run ./cmd/clickpe relay
```

Setup imports/publishes `workflows/ingestion-receipt.json` and briefly restarts n8n.
It preserves/generates a private webhook token in `.env` and imports credentials
through stdin into n8n's encrypted store. Exported workflow JSON contains no secrets.

The relay claims one due event, sends its IDs, and marks delivery only after n8n
saves a receipt and acknowledges those IDs. Failed requests remain pending with
5–60 second backoff. A 30-second claim expires after a relay crash; duplicate
deliveries reuse the receipt. `relay-once` attempts at most one due event.

Local endpoint: `http://127.0.0.1:5678/webhook/clickpe-ingestion-receipt`.
Override `RELAY_WEBHOOK_URL` for another endpoint. Restart the relay after a lost
database connection. This workflow records receipt only; matching is still pending.
