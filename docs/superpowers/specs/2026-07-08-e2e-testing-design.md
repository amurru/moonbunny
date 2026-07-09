# End-to-End Test System for Moonbunny

- **Date:** 2026-07-08
- **Status:** Approved (design phase)
- **Owner:** Moonbunny maintainers

## 1. Background and motivation

Moonbunny is a Go security "spearhead" tool: an embedded Lua engine (gopher-lua)
with **full system access** (shell, file I/O, network), exposed through a gRPC
API and an MCP HTTP/SSE interface, optionally secured with mTLS, deployed as a
single binary with its configuration appended in the MBXC format and read back
from itself at startup. Two binaries are produced: `moonbunny` (server) and
`xiaotu` (configuration CLI).

The current test suite is solid for unit and service-level integration coverage
(~55 tests, race-clean), but it is not end-to-end. Every gRPC test drives the
server over an in-memory `bufconn` and hands it `config.DefaultConfig()` in
process. That bypasses everything that makes Moonbunny a *deployed system*:

- The MBXC "read embedded config from self at startup" path (the server exits
  with code 1 if no packed config is present).
- Real TCP binding and a real mTLS handshake with generated certificates.
- MCP served over real HTTP.
- Fire-and-forget UDP telemetry actually arriving at an admin endpoint.
- The `xiaotu pack` -> run-binary deployment lifecycle.
- Full-system-access Lua touching the shell, filesystem, and network.

This spec defines a **fully automatic, containerized end-to-end test system**
that closes that gap and runs identically on a developer laptop and in CI with a
single command.

## 2. Goals

- **Fully automatic.** One command (`make e2e`) brings the system up, runs every
  scenario, and tears it down. No manual steps. The same command runs in CI.
- **Real end-to-end.** A real packed binary boots in a container, real clients
  connect over a real network with real mTLS, real UDP telemetry lands in a real
  collector, and full-system-access Lua runs for real.
- **Safe isolation.** Full-system-access Lua runs inside a container that is the
  trust boundary; it cannot reach the host.
- **Debuggable.** The topology is a declarative compose file that can be started
  by hand, and the test driver can run a single test.

## 3. Non-goals (out of scope for v1)

- Full-VM (QEMU/KVM) isolation tier. Containers provide sufficient isolation for
  v1; a VM tier can be layered on later for hostile-Lua security testing.
- Performance/load testing (concurrency profiling, throughput benchmarks).
- Testing services not yet implemented (`PolicyService`, `CancelExecution`,
  `proto/lua/*`).
- Testing on Windows containers (Linux only for v1).

## 4. Approach

The chosen approach is **in-network tester, baked-config server, e2e-local
certificates** over Docker Compose, with a Go test driver.

- The Go e2e driver runs as a `tester` service **inside the compose network** and
  reaches the other services by DNS name. This makes the run fully
  self-contained and identical locally and in CI.
- A single `moonbunny` image is built multi-stage: compile `moonbunny` and
  `xiaotu`, then `xiaotu pack` the e2e configuration into the binary, then run
  it. A healthy boot *is* the deploy-lifecycle assertion: it proves the binary
  read its embedded MBXC config and came up serving.
- Certificate fixtures are produced by a small e2e-local generator, not by the
  product cert tooling, so test infra does not bloat the shipped binary.

Two decisions folded into this approach:

- **One mTLS server, not two.** The server reads configuration only from embedded
  MBXC (`config.ReadEmbeddedConfig`, last 1024 bytes of the binary); there is no
  runtime config-file override for the server. One image is therefore baked with
  mTLS enabled, and the tester always presents a client certificate. Every gRPC
  test then exercises mTLS implicitly, and a dedicated test covers rogue-certificate
  rejection. No coverage is lost; one image is produced instead of two.
- **MCP stays plaintext HTTP** (as it is today). Only gRPC uses mTLS. MCP tests
  need no certificates.

An important constraint surfaced during design: the Lua `network.*` functions
shell out to `curl` and `nslookup`, and `system.execute` uses `sh -c`. The e2e
server image therefore cannot be distroless. It is based on **alpine** with
`ca-certificates`, `curl`, and `bind-tools` (for `nslookup`) installed, and ships
`sh` via busybox.

## 5. Topology

A Docker Compose stack on a private bridge network (`mbnet`) with three services:

```
                      mbnet (compose bridge)
   +-----------------------------------------------------+
   |                                                     |
   |  +------------+  UDP JSON :5140   +-------------+   |
   |  | moonbunny  | ----------------> |  collector  |   |
   |  | gRPC :50051|                   | UDP :5140   |   |
   |  | MCP  :50052|  <--- HTTP tools  | HTTP :8080  |   |
   |  | (mTLS on)  |      list/call/SSE| GET /entries|   |
   |  +-----+------+                  +-------------+   |
   |        | gRPC (mTLS)                     ^          |
   |        | client cert                     | HTTP poll|
   |  +-----v------+  rogue cert (rejected)   |          |
   |  |   tester   | -------------------------+          |
   |  | Go e2e     |  also: HTTP MCP -> moonbunny:50052  |
   |  +------------+                                     |
   +-----------------------------------------------------+
        bind-mount e2e/certs -> /certs (moonbunny, ro), /clientcerts (tester, ro)
```

### 5.1 `moonbunny` service

- Image built from `e2e/Dockerfile.moonbunny`, multi-stage:
  1. `golang:1.25` builds `moonbunny` and `xiaotu` from source.
  2. `xiaotu pack` bakes the e2e config:
     - `grpc.host=0.0.0.0`, `grpc.port=50051`
     - `mcp.host=0.0.0.0`, `mcp.port=50052`
     - `auth.mtls.enabled=true`, `cert_file=/certs/server.crt`,
       `key_file=/certs/server.key`, `ca_cert_file=/certs/ca.crt`
     - `logging.remote_enabled=true`,
       `logging.remote_endpoint=udp://collector:5140`
  3. Final stage `alpine` + `apk add --no-cache ca-certificates curl bind-tools`,
     copies the packed binary in.
- Healthcheck: best-effort HTTP probe of the MCP port (`:50052`) using the
  busybox `wget` shipped with alpine. This is best-effort only; the authoritative
  readiness gate is the tester's retry/backoff `waitFor` (section 11), so a
  too-early healthcheck never causes a flake.
- `e2e/certs` bind-mounted read-only at `/certs`.

### 5.2 `collector` service

- Tiny Go program at `e2e/collector/main.go`:
  - Listens on UDP `:5140`, parses each packet as a JSON log line, stores the raw
    payloads in an in-memory slice guarded by a mutex.
  - Exposes HTTP on `:8080`: `GET /entries` returns the captured payloads as a
    JSON array; `DELETE /entries` clears them (used between tests).
- Healthcheck: HTTP probe on `:8080`.

### 5.3 `tester` service

- Image built from `e2e/Dockerfile.tester`, multi-stage:
  1. `golang:1.25` compiles the e2e test binary:
     `go test -tags=e2e -c -o /e2e.test ./test/e2e`.
  2. Final stage copies `/e2e.test` and runs it as the entrypoint with
    `-test.v`.
- `depends_on` `moonbunny` and `collector` with `condition: service_healthy`.
- Reads endpoint and certificate locations from environment variables (set in
  compose), so the **same binary** can be run on-host against published ports for
  debugging:
  - `MB_GRPC_ADDR` (e.g. `moonbunny:50051`)
  - `MB_MCP_ADDR` (e.g. `moonbunny:50052`)
  - `MB_COLLECTOR_URL` (e.g. `http://collector:8080`)
  - `MB_CLIENT_CERT`, `MB_CLIENT_KEY`, `MB_CA_CERT`
  - `MB_ROGUE_CLIENT_CERT`, `MB_ROGUE_CLIENT_KEY`
- `e2e/certs` bind-mounted read-only at `/clientcerts`.

### 5.4 Certificates

`e2e/gen-certs/main.go` (a small Go program using `crypto/x509`) generates, into
`e2e/certs/`:

- `ca.crt` / `ca.key` - the trusted CA.
- `server.crt` / `server.key` - server certificate with SANs `moonbunny`,
  `localhost`, and `127.0.0.1`, signed by the trusted CA.
- `client.crt` / `client.key` - a client certificate signed by the trusted CA
  (used by the tester for valid connections).
- `rogue-ca.crt` / `rogue-ca.key` - an unrelated CA.
- `rogue-client.crt` / `rogue-client.key` - a client certificate signed by the
  rogue CA (used to assert rejection).

The `moonbunny` server is configured with only the trusted CA, so the rogue
client's handshake must fail. `e2e/certs/` is gitignored.

## 6. Scenario to test mapping

All test files live under `test/e2e/`, carry the build constraint
`//go:build e2e`, and use package name `e2e`. Shared helpers live in
`harness_test.go`.

| File | Test | Key assertions |
|---|---|---|
| `deploy_grpc_test.go` | `TestDeployBootFromEmbeddedConfig` | container healthy + `GetHealth=SERVING` + `GetVersion` non-empty; proves the MBXC read-from-self path worked (exit code 1 otherwise). |
| | `TestScriptLifecycle` | Load -> List(1) -> GetInfo -> Reload -> Validate -> Unload. |
| | `TestExecution` | Execute inline source; Execute a named function; `ExecuteBatch` (2 successful / 1 failed); `ExecuteStream` (N OUTPUT messages then one COMPLETE with the concatenated output); `ListExecutions`; `GetExecutionStatus`; `GetStats` / `GetVMStats` / `GetExecutionStats` counters reflect activity. |
| `mtls_test.go` | `TestMTLSHandshake` | dial `moonbunny:50051` with the trusted client certificate -> an `Execute` RPC succeeds. |
| | `TestRogueClientRejected` | dial with the rogue client certificate -> the connection/RPC fails with a TLS or transport error and never succeeds. |
| `mcp_telemetry_test.go` | `TestMCPToolsList` | HTTP `POST tools/list` response contains the `execute_lua` tool. |
| | `TestMCPToolsCallInline` | HTTP `POST tools/call` with `{source}` returns the expected text in `content`. |
| | `TestToolRegistrySync` | `RegisterTool` over gRPC -> the tool appears in HTTP `tools/list` -> HTTP `tools/call` by name returns the expected result -> `UnloadScript` of the backing script -> the tool is gone from `tools/list`. |
| | `TestMCPSSE` | `GET /sse` opens the stream and receives the `event: connected` greeting. Verified in source: the `/sse` handler emits only this greeting, then blocks on an internal channel nothing writes to, so tool results are not pushed over SSE today; this test asserts the SSE handshake only. |
| | `TestUDPTelemetry` | after generating server activity, `GET collector/entries` returns at least one JSON packet whose payload matches an emitted log line (for example `moonbunny starting`). |
| `lua_fullaccess_test.go` | `TestLuaShellExec` | a script calling `system.execute("echo hi")` returns the command output. |
| | `TestLuaFileIO` | a script using `io.write` then `io.read` round-trips a known string. |
| | `TestLuaNetwork` | a script calling `network.get("http://collector:8080/entries")` returns the collector response body; proves network egress works inside the container and stays within `mbnet`. |
| | `TestLuaEnv` | `system.setenv` then `system.getenv` round-trips a value. |

### 6.1 Shared harness (`harness_test.go`)

- `dialGRPC()` builds `grpc.ClientConn` to `$MB_GRPC_ADDR` using
  `credentials.NewTLS` loaded from `$MB_CLIENT_CERT`/`$MB_CLIENT_KEY` with
  `$MB_CA_CERT` as the root, and ServerName `moonbunny`.
- `dialGRPCRogue()` does the same with the rogue cert material, for the rejection
  test.
- `mcpCall(method, params)` performs the HTTP POST to `$MB_MCP_ADDR` and returns
  the decoded JSON.
- `waitFor(fn, timeout)` retries with backoff (used for readiness and telemetry
  polling).
- `pollCollector(substring, timeout)` wraps `waitFor` over `GET /entries` and
  optionally clears via `DELETE /entries` first.

### 6.2 Wire-format notes (verified against source)

These facts were confirmed by reading the implementation and constrain the
harness:

- **MCP responses are raw JSON objects, not JSON-RPC envelopes.** `POST /`
  returns the handler map directly: `tools/list` -> `{"tools":[...]}`,
  `tools/call` -> `{"content":[{"type":"text","text":"..."}],"isError":bool}`.
  `mcpCall` must decode these shapes, not a `{"jsonrpc","result"}` envelope.
- **Each UDP telemetry packet is one JSON `LogEntry`**
  (`{"timestamp","level","message","fields"}`), one datagram per entry, flushed
  promptly. The collector parses each datagram as one JSON object;
  `TestUDPTelemetry` looks for an entry whose `message` is `moonbunny starting`
  (emitted by `main.go` on boot).
- **Rogue-cert rejection is enforced by the server.** `pkg/grpc` sets
  `ClientAuth: tls.RequireAndVerifyClientCert` with `ClientCAs` = the trusted CA
  loaded from `ca_cert_file`. A client certificate signed by any other CA fails
  the TLS handshake, which is exactly what `TestRogueClientRejected` asserts.
- **`ExecuteStream` with a `FunctionName` runs the whole script** (function-call
  streaming is unsupported). The stream test uses inline source with multiple
  `print()` calls.

## 7. Repo layout

```
e2e/
  docker-compose.e2e.yml
  Dockerfile.moonbunny
  Dockerfile.tester
  gen-certs/main.go          # CA + server(SANs) + client + rogue(CA+client)
  collector/main.go          # UDP :5140 receiver + HTTP :8080 /entries
  certs/                     # generated at runtime (gitignored)
  .gitignore
test/e2e/
  harness_test.go            # shared env-driven helpers
  deploy_grpc_test.go
  mtls_test.go
  mcp_telemetry_test.go
  lua_fullaccess_test.go
```

## 8. Build and run (Makefile targets)

- `e2e-certs` - runs `go run ./e2e/gen-certs` into `e2e/certs/`.
- `e2e-build` - `docker compose -f e2e/docker-compose.e2e.yml build`.
- `e2e` - `e2e-certs && e2e-build` then
  `docker compose -f e2e/docker-compose.e2e.yml run --rm tester`
  (dependencies auto-start through `depends_on` + healthchecks; the tester's exit
  code propagates as the make target's exit code), then `e2e-down` on exit.
- `e2e-down` - `docker compose -f e2e/docker-compose.e2e.yml down -v`.
- `e2e-host` (escape hatch) - publishes the moonbunny/collector ports to the host
  and runs `go test -tags=e2e ./test/e2e` locally for IDE debugging.

`make e2e` is the single entry point, identical on laptop and CI.

## 9. CI integration

A new `e2e` job is added to `.github/workflows/ci.yml`, parallel to the existing
`build-test` job. It runs on `ubuntu-latest` (Docker and Docker Compose are
preinstalled), sets up Go 1.25.4, and runs `make e2e`. The job fails if any e2e
test fails. Build/test/vet/gofmt continue to gate the existing job.

## 10. Containment and isolation

The `moonbunny` container is the trust boundary for full-system-access Lua.

- No host directories are mounted into the moonbunny container except the
  read-only certificate directory.
- The container runs on the alpine root filesystem; the Lua VM, `sh`, `curl`, and
  `nslookup` all execute inside it.
- v1 asserts the **positive** capabilities (shell, file I/O, and network calls
  succeed) and relies on containerization for the **negative** guarantee that
  nothing reaches the host. `TestLuaNetwork` targets the collector on the private
  network, which both proves egress works and confirms traffic stays within
  `mbnet`.

## 11. Error handling and robustness

- **Readiness.** Every client connection is wrapped in `waitFor` retry/backoff,
  not only in the compose healthcheck, so slow container boots do not flake.
- **Infra-vs-test separation.** If `moonbunny` never becomes healthy, the tester
  fails fast with a distinct "harness unreachable" message before running any
  scenario, so an infrastructure failure is not mistaken for a product failure.
- **Determinism.** Services address each other by DNS name on fixed internal
  ports; no host port bindings in the primary path.
- **Cleanup.** `e2e-down` always runs (a trap in the make target and in CI), so
  no containers or volumes leak across runs. The suite is idempotent and
  re-runnable.

## 12. Harness validity (self-checks)

- `TestDeployBootFromEmbeddedConfig` is the harness smoke test: a pass proves the
  images built, the configuration was packed and read back, the network came up,
  and the mTLS credentials are trusted. If it fails, the remaining tests are not
  worth interpreting.
- `TestMTLSHandshake` proves the certificate fixtures are mutually consistent.
- `TestUDPTelemetry` proves the collector wiring is correct end to end.

## 13. Acceptance criteria

- `make e2e` runs to completion with exit code 0 from a clean checkout on Linux,
  starting from nothing but source and the Go toolchain.
- All tests listed in section 6 run against real containers and pass.
- `make e2e` is wired into CI and fails the build on any e2e regression.
- Injecting a deliberate product regression (for example, breaking Lua output
  capture) causes a specific, clearly-named test to fail rather than the harness
  silently passing.
- `make e2e-down` leaves no running containers or volumes behind.

## 14. Future work (explicitly deferred)

- A VM tier (QEMU/KVM) for hostile-Lua and cross-kernel security testing, layered
  as a second fidelity level behind the container suite.
- Load/performance tests (concurrent execution, throughput profiling).
- Automatic coverage of new RPCs as `PolicyService`, `CancelExecution`, and the
  `proto/lua/*` services are implemented.
