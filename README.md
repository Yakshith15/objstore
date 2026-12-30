# objstore

A small replicated object store in Go, built to learn how storage systems work:
durable writes, checksums, replication, quorum and failure recovery.

**Work in progress.** Don't trust it with your only copy of anything.

- [Design](docs/design.md)

## Run

```bash
OBJSTORE_NODE=node-1 go run ./cmd/objstore
curl localhost:9400/healthz
```

| Setting | Default | Meaning |
|---|---|---|
| `OBJSTORE_NODE` | required | This node's name. Unique, and never changes |
| `OBJSTORE_ADDR` | `127.0.0.1:9400` | Address to listen on |
| `OBJSTORE_DATA_DIR` | `data` | Folder for blobs and the database |

## Test

```bash
go test -race ./...
```
