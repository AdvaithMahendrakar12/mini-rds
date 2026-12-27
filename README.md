# MiniRDS

A replicated key-value database in Go, run like a tiny managed database service
on Kubernetes. A learning project, not production software.

**Status:** stage 1 in progress. A single node stores keys durably and recovers
from crashes; replication comes in stage 2.

| Stage | Goal | Status |
|---|---|---|
| 1 | Single node: WAL, fsync, crash recovery | In progress |
| 2 | Leader + 2 followers replicating the WAL | Planned |
| 3 | Run on Kubernetes | Planned |
| 4 | Automatic failover with no acknowledged writes lost | Planned |
| 5-7 | Backups, observability and chaos tests, public demo | After stage 4 |

## Layout

- `cmd/minirds`: the server binary
- `internal/wal`: write-ahead log
- `internal/store`: key-value state, rebuilt from the WAL on start
- `internal/server`: HTTP API
- `internal/faultfs`: simulated power loss for crash tests
- `docs/`: build log and design notes

## Try it

```sh
go run ./cmd/minirds -addr :8080 -data ./data
curl -X PUT --data 'Advaith' localhost:8080/kv/user:42   # 204 once fsynced
curl localhost:8080/kv/user:42                           # Advaith
curl -X DELETE localhost:8080/kv/user:42
```

## Development

With `make`: `make check` runs formatting, vet and tests; `make run` starts a node.
Without it: `go vet ./...`, `go test ./...`, `go run ./cmd/minirds`.

## Known limits

- The planned public demo uses a single VPS, so all replicas share one machine.
  It can show process and pod failure, but not the loss of a node.
