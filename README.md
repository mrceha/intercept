<div align="center">

# ⚡ Intercept

**Lightweight HTTP/HTTPS Intercepting Proxy with Web Dashboard**

[![Go 1.21+](https://img.shields.io/badge/go-1.21+-00ADD8?style=flat-square&logo=go&logoColor=white)](https://golang.org)
[![License: MIT](https://img.shields.io/badge/license-MIT-green?style=flat-square)](LICENSE)
[![No Dependencies](https://img.shields.io/badge/dependencies-stdlib_only-brightgreen?style=flat-square)]()

*A single-binary alternative to Burp Suite for HTTP traffic inspection and manipulation.*

</div>

---

Intercept is a lightweight web security testing proxy built entirely in Go. It captures HTTP/HTTPS traffic via a local proxy, displays it in a real-time web dashboard, and provides tools to replay, modify, and analyze requests. The entire UI is embedded in the binary — no Node.js, no npm, no external files.

## Features

- **HTTP/HTTPS interception** — Full MITM proxy with dynamic per-host TLS certificate generation
- **Real-time dashboard** — Live request feed via Server-Sent Events (SSE), no polling
- **Request inspector** — View request/response headers, body, status, timing
- **Repeater** — Modify and replay any intercepted request with custom headers/body
- **Decoder** — Base64, URL, and Hex encode/decode utility
- **Search & filter** — Filter by method, search by URL/host/path
- **Single binary** — Web UI embedded via `go:embed`, zero runtime dependencies

## Quick Start

```bash
go install github.com/mrceha/intercept/cmd/intercept@latest
intercept
```

Or build from source:

```bash
git clone https://github.com/mrceha/intercept.git
cd intercept
go build -o intercept ./cmd/intercept
./intercept
```

Then:
1. Configure your browser proxy to `localhost:8080`
2. Open `http://localhost:8888` for the dashboard
3. Browse normally — all traffic appears in real-time

## Architecture

```
cmd/intercept/              Entry point, flag parsing, signal handling
internal/
├── proxy/
│   ├── proxy.go            HTTP/HTTPS intercepting proxy (MITM)
│   └── certs.go            Dynamic TLS certificate authority
├── api/
│   ├── api.go              REST API + SSE streaming server
│   └── decode.go           Encoding/decoding utility
└── store/
    └── store.go            Thread-safe request storage with pub/sub
web/
├── embed.go                go:embed wrapper
└── static/
    ├── index.html           Dashboard layout
    ├── style.css            Dark theme UI
    └── app.js               Client-side logic
```

## How HTTPS Interception Works

When a client sends a `CONNECT` request (HTTPS tunnel):

1. Intercept hijacks the raw TCP connection
2. Sends `200 Connection Established` back to the client
3. Generates a TLS certificate for the target hostname, signed by an ephemeral CA
4. Performs a TLS handshake with the client using the generated certificate
5. Reads the now-decrypted HTTP request
6. Forwards it to the real server and captures the response
7. Returns the response through the TLS tunnel

Certificates are cached per-hostname with automatic eviction. The CA is regenerated each session.

## API Endpoints

| Method | Path | Description |
|---|---|---|
| GET | `/api/requests` | List all captured requests |
| GET | `/api/requests/{id}` | Get a specific request by ID |
| GET | `/api/stream` | SSE real-time request feed |
| POST | `/api/repeat` | Replay a request with modifications |
| POST | `/api/decode` | Encode/decode utility |
| POST | `/api/clear` | Clear request history |
| GET | `/api/stats` | Aggregated traffic statistics |

## Configuration

```bash
intercept --proxy :8080 --ui :8888
```

| Flag | Default | Description |
|---|---|---|
| `--proxy` | `:8080` | Proxy listener address |
| `--ui` | `:8888` | Web dashboard address |

## Intended Use

This tool is for **authorized security testing and development debugging**. Only intercept traffic from systems you own or have explicit permission to test.

## License

MIT — see [LICENSE](LICENSE).
