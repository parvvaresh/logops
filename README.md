# LogOps — Backend (Phase 1)

An educational log-management lab: five Go services that talk over Core NATS and write structured JSON logs to stdout. It simulates a realistic order, payment and notification flow so that in Phase 2 the logs can be collected and analyzed with Grafana Alloy, Loki and Grafana.

**Contents**

- [Quick start](#quick-start)
- [Architecture](#architecture)
- [API](#api)
- [Testing](#testing)
- [Logging and trace IDs](#logging-and-trace-ids)
- [NATS messaging](#nats-messaging)
- [Running without Docker](#running-without-docker)
- [Project structure](#project-structure)
- [Limitations and next steps](#limitations-and-next-steps)

## Quick start

**Prerequisites:** Docker Engine or Docker Desktop with the Docker Compose v2 plugin. Run all commands from the project root.

```bash
cp .env.example .env
docker compose up -d --build
docker compose ps
curl -i http://127.0.0.1:8080/readyz
```

Once all NATS subscriptions are registered, `/readyz` returns:

```json
{"status":"ready"}
```

To stop the lab:

```bash
docker compose down
```

> Only the Gateway is published on the host's local address. NATS and its internal monitoring are not reachable from outside the Compose network. The default login values are for the lab only.

## Architecture

```text
Client (HTTP)
      |
API Gateway :8080
      |
      +--- NATS request/reply ---> Auth Service
      |
      +--- NATS request/reply ---> Order Service
                                     |
                                     +--- NATS request/reply ---> Payment Service
                                     |
                                     +--- NATS publish ---------> Notification Service

All 5 Go services ---> stdout as JSON lines
```

| Service | Role |
|---|---|
| **API Gateway** | The only HTTP entry point. Validates requests, authenticates through NATS and generates the trace ID. It has no direct connection to the HTTP port of any other service. |
| **Auth Service** | Checks the demo username and password and issues a random token valid for one hour. Also validates tokens over NATS. |
| **Order Service** | Stores orders in memory. Computes the amount server-side (€10 per unit), gets the payment result over NATS and stores the final status. |
| **Payment Service** | Does not process real payments. Simulates success, decline or a delay depending on the selected scenario. |
| **Notification Service** | Receives order status-change events asynchronously and writes the result to the log. No real SMS or email is sent. |

The startup code is shared, but in Compose each service runs as its own container and independent process. This keeps the first educational phase simple.

## API

| Method | Path | Authorization | Result |
|---|---|---|---|
| GET | `/healthz` | None | Gateway liveness |
| GET | `/readyz` | None | Checks NATS and the readiness of all four services |
| POST | `/api/v1/auth/login` | None | Obtain a token |
| POST | `/api/v1/orders` | Bearer | Create an order and simulate payment |
| GET | `/api/v1/orders/{id}` | Bearer | Get an order belonging to the user |

### 1. Get a token

```bash
curl -sS -X POST http://127.0.0.1:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"demo","password":"logops-demo-only"}'
```

Put the `access_token` value in the `TOKEN` variable. If `jq` is installed, you can fetch it directly:

```bash
TOKEN=$(curl -fsS http://127.0.0.1:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"demo","password":"logops-demo-only"}' | jq -r '.access_token')
```

### 2. Create an order

```bash
curl -i -X POST http://127.0.0.1:8080/api/v1/orders \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -H 'X-Trace-ID: demo-001' \
  -d '{"product":"headphones","quantity":2,"payment_mode":"success"}'
```

Sample response (the `id` and time values differ on each run):

```json
{
  "id": "ord-example",
  "user_id": "demo-user",
  "product": "headphones",
  "quantity": 2,
  "amount_cents": 2000,
  "currency": "EUR",
  "status": "paid",
  "created_at": "2026-12-17T20:00:00Z"
}
```

**Payment modes**

| `payment_mode` | Final order status | Simulated behavior |
|---|---|---|
| `success` | `paid` | The payment is approved |
| `decline` | `payment_failed` | The payment is declined and an ERROR is logged |
| `timeout` | `payment_unknown` | The payment does not respond within 2.5 seconds, and the Order Service's deadline is 1.2 seconds |

In all three cases the order is created, so HTTP 201 is returned and the payment status is given inside the JSON. This is intentional: a declined payment is not the same as failing to create the order. In the timeout case the status is unknown, and counting it as a definitively failed payment could, in a real system, lead to a wrong repeat payment.

### 3. Get an order

```bash
ORDER_ID="put the real order ID here"
curl -sS "http://127.0.0.1:8080/api/v1/orders/$ORDER_ID" \
  -H "Authorization: Bearer $TOKEN"
```

## Testing

### Automated tests

```bash
go test ./...
go vet ./...
```

### Scripts

```bash
bash scripts/demo.sh
python3 scripts/smoke_test.py
python3 scripts/traffic.py --count 30 --interval 0.25
```

The scripts require Python 3, and `demo.sh` also requires `curl`. If you changed the username or password in Compose, set them in the environment where you run the scripts as well.

### Verification status

Results when the project was built:

- Go compilation and tests succeeded.
- A real NATS Server 2.11.8 and five independent Go processes were run.
- The success path, payment decline, timeout, invalid input, authentication and order retrieval were tested.
- A shared trace ID was verified programmatically in the JSON logs of all five processes.
- Docker Compose could not be run in the build environment. The Compose file is prepared for local use, but the containers themselves have not been tested.

## Logging and trace IDs

All Go processes use `log/slog` and write JSON to stdout. Docker keeps the logs with the `json-file` driver, and file rotation is configured in Compose.

Example log line:

```json
{"time":"2026-12-17T20:00:00Z","level":"ERROR","msg":"payment declined","service":"payment-service","trace_id":"demo-001","subject":"logops.payment.process","order_id":"ord-example","amount_cents":2000,"error_code":"payment_declined"}
```

| Field | Purpose |
|---|---|
| `time` | Time of the event |
| `level` | DEBUG / INFO / WARN / ERROR |
| `msg` | Description of the event |
| `service` | Service name |
| `trace_id` | Request ID shared across multiple services |
| `subject` | The related NATS subject |
| `duration_ms` | Duration of the operation, in the RPC or HTTP completion log |
| `status` | HTTP code or request error code |
| `error_code` | Searchable error code |
| `order_id`, `order_status` | Order ID and status, in logs related to the order |

**Viewing logs**

```bash
# Follow all services
docker compose logs -f api-gateway auth-service order-service payment-service notification-service

# Find every event of one request (here, the one sent above with demo-001)
docker compose logs --no-log-prefix api-gateway auth-service order-service payment-service notification-service | grep '"trace_id":"demo-001"'
```

**Notes**

- Passwords, tokens and raw request or response bodies are never written to the logs.
- The Gateway replaces an invalid trace ID.
- In Phase 2, Alloy will collect these JSON lines, Loki will store them and Grafana will display them. Use `service` and `level` as low-cardinality labels, and keep `trace_id` as a JSON field rather than a high-cardinality label.

## NATS messaging

| Subject | Pattern | Consumer |
|---|---|---|
| `logops.auth.login` | Request/Reply | Auth |
| `logops.auth.validate` | Request/Reply | Auth |
| `logops.order.create` | Request/Reply | Order |
| `logops.order.get` | Request/Reply | Order |
| `logops.payment.process` | Request/Reply | Payment |
| `logops.events.order.updated` | Pub/Sub | Notification |
| `logops.ready.<service>` | Request/Reply | Each service |

In request/reply the sender waits for a response, and every request has a timeout. In pub/sub the sender does not wait for the result of the notification. Core NATS does not guarantee durable delivery or recovery of old messages.

Internal message format:

```json
{
  "trace_id": "demo-001",
  "user_id": "demo-user",
  "data": {
    "product": "headphones",
    "quantity": 2,
    "payment_mode": "success"
  }
}
```

The Gateway checks authentication status and puts the validated user ID in the envelope. For this lab, NATS is treated as a trusted internal network. In a serious environment, NATS credentials and subject permissions should also be configured.

## Running without Docker

Optional. You need Go 1.23 or a compatible version and the `nats-server` binary.

```bash
go mod download
go build -o bin/logops ./cmd/logops
nats-server -a 127.0.0.1 -p 4222
```

In five separate terminals, run the following from the project root. Each command is an independent process.

```bash
SERVICE=auth-service DEMO_PASSWORD=logops-demo-only ./bin/logops
SERVICE=order-service ./bin/logops
SERVICE=payment-service ./bin/logops
SERVICE=notification-service ./bin/logops
SERVICE=api-gateway HTTP_ADDR=127.0.0.1:8080 ./bin/logops
```

## Project structure

```text
logops-backend/
├── cmd/logops/main.go         # Process startup based on SERVICE
├── internal/
│   ├── model/                 # DTOs and shared contracts
│   ├── bus/                   # NATS RPC, publish and logging
│   ├── platform/              # JSON logger
│   ├── gateway/               # HTTP API and middleware
│   └── services/              # auth, order, payment, notification
├── scripts/                   # demo, smoke test, traffic generator
├── Dockerfile
├── compose.yaml
├── .env.example
├── go.mod
├── go.sum
└── README.md
```

## Limitations and next steps

This is a local educational MVP, not a real store service.

- **State is in memory.** Orders and tokens live in RAM and are erased on restart. Do not run multiple replicas of Auth and Order for now.
- **Everything external is simulated.** Payment and notification are simulations. Do not enter card details or make real payments.
- **Best-effort delivery.** Event delivery over Core NATS is best-effort. Durable queues, an outbox, idempotency and reconciliation are not implemented.
- **Not production-hardened.** The default password is for teaching only. TLS, NATS authentication, rate limiting, persistent users and secure secret management must be added in a production version. Dependency and image versions are pinned to reproduce the lab environment; before real use, update to supported versions and run a security review.
- **No observability stack yet.** Grafana, Loki, Alloy and dashboards are not added, because this phase is backend only.
