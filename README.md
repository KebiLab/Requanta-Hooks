# Requanta Hooks

**Capture, inspect, and replay webhooks from one local-first workspace.**

Requanta Hooks gives every integration its own unguessable receiving URL. Incoming requests are retained locally, appear live in the browser, and can be replayed to another HTTP endpoint with the original method, payload, and safe headers.

```text
Sender ──POST──> /hooks/{secret-token} ──> JSON store
                                          ├── live dashboard (SSE)
                                          └── replay ──> destination URL
```

## What it does

- Create isolated inboxes with private receiving URLs.
- Capture any HTTP method, headers, query string, body, source address, and arrival time.
- Show new requests instantly through Server-Sent Events.
- Inspect formatted JSON payloads, text payloads, binary payloads, and headers.
- Replay an event to an HTTP or HTTPS URL and retain the response status, duration, and preview.
- Persist state to a single local JSON file with bounded event retention.
- Run as one Go binary or one Docker container — no database or frontend build step required.

## Quick start

### Go

Requires Go **1.24+**.

```bash
git clone https://github.com/KebiLab/Requanta-Hooks.git
cd Requanta-Hooks
go run ./cmd/requanta
```

Open [http://localhost:8080](http://localhost:8080), create an inbox, then send a request to its receiving URL.

```bash
curl -X POST "http://localhost:8080/hooks/YOUR_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"type":"payment.completed","amount":4200}'
```

### Docker Compose

```bash
docker compose up --build
```

The compose file mounts a named volume, so captured data survives container restarts.

## Configuration

All configuration is optional and uses environment variables.

| Variable | Default | Purpose |
| --- | --- | --- |
| `REQUANTA_ADDR` | `:8080` | Address that the HTTP server listens on. |
| `REQUANTA_BASE_URL` | derived from request | Public base URL used when the dashboard creates receiving URLs. Set this behind a reverse proxy. |
| `REQUANTA_DATA_FILE` | `data/requanta.json` | JSON data file location. |
| `REQUANTA_MAX_BODY_BYTES` | `1048576` | Maximum accepted webhook body size. |
| `REQUANTA_MAX_EVENTS` | `500` | Number of recent events retained per inbox. |
| `REQUANTA_REPLAY_TIMEOUT` | `15s` | Timeout for a replay request. |

Example behind a public HTTPS proxy:

```bash
REQUANTA_BASE_URL=https://hooks.example.com \
REQUANTA_MAX_EVENTS=1000 \
go run ./cmd/requanta
```

## HTTP API

The dashboard is only a client for this API, so Requanta can also be scripted or integrated into tests.

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/health` | Health and build version. |
| `GET` | `/api/inboxes` | List inboxes. |
| `POST` | `/api/inboxes` | Create an inbox from `{"name":"Stripe sandbox"}`. |
| `GET` | `/api/inboxes/{inboxID}` | Get an inbox. |
| `DELETE` | `/api/inboxes/{inboxID}` | Delete an inbox and its events. |
| `GET` | `/api/inboxes/{inboxID}/events?limit=100` | List retained events, newest first. |
| `GET` | `/api/inboxes/{inboxID}/events/{eventID}` | Get one event. |
| `POST` | `/api/inboxes/{inboxID}/events/{eventID}/replay` | Replay an event using `{"target_url":"https://example.com"}`. |
| `GET` | `/api/inboxes/{inboxID}/stream` | Live event stream using SSE. |
| `*` | `/hooks/{token}` | Receive a webhook with any HTTP method. |

### Scripted example

```bash
# Create a receiving endpoint
curl -s http://localhost:8080/api/inboxes \
  -X POST -H "Content-Type: application/json" \
  -d '{"name":"GitHub development"}'

# Check the server
curl -s http://localhost:8080/api/health
```

## Development

```bash
make run      # Run locally
make test     # Run all tests
make vet      # Run go vet
make build    # Create bin/requanta
make fmt      # Format source code
```

The CI workflow checks formatting, tests, `go vet`, and the production build on every push and pull request.

## Design notes

The UI is embedded in the Go binary and deliberately keeps its own visual language: an HTTP signal trace, a high-contrast inspector, and a quiet utility-oriented palette. It has no external fonts, JavaScript packages, or CDN dependency.

## Security notes

- Inbox tokens are generated with `crypto/rand`, but treat every endpoint URL as a secret.
- Captured bodies can contain credentials or personal data. Keep the data file private and do not expose the dashboard without access control.
- Replay intentionally sends requests to arbitrary HTTP(S) addresses, which is useful in development but can become an SSRF risk. Put Requanta behind authentication and a network boundary when exposing it beyond your machine.
- Hop-by-hop headers, `Host`, and `Content-Length` are not copied during replay; Requanta adds `X-Requanta-Replay: true`.

## License

[MIT](LICENSE) © 2026 KebiLab.
