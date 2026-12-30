# REST and event delivery

[English](api.md) · [日本語](api.ja.md) · [Architecture](README.md)

Maintain the HTTP contract in `api/openapi.yaml`. Generate Go types and server interfaces with oapi-codegen. Use Orval for TypeScript clients and API validation schemas in Zod. Define SSE event payloads in the contract and handle stream framing separately.

| Example | Purpose |
| --- | --- |
| `GET /api/v1/workflows` | List definitions for the selected instance |
| `POST /api/v1/workflows/{id}/runs` | Start a run from a snapshot |
| `GET /api/v1/runs/{id}` | Read current state and its event cursor |
| `POST /api/v1/runs/{id}/cancel` | Request cancellation |
| `GET /api/v1/runs/{id}/events` | Stream SSE for one run |

## Reconnecting without gaps

Read state and cursor from the same snapshot. Subscribe after that cursor. On reconnect, send `Last-Event-ID`. Read persisted events in run order, including events committed while catching up. Deduplicate by run and event ID. If the cursor is unavailable, reload state and its cursor.

For example, after receiving event 41 twice, apply it once and continue at 42. Large logs are read separately. Approval responses use authenticated REST requests.
