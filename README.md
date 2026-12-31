# objstore

A small replicated object store in Go, built to learn how storage systems work:
durable writes, checksums, replication, quorum and failure recovery.

**Work in progress.** Don't trust it with your only copy of anything.

- [Design](docs/design.md)

## Run

```bash
export OBJSTORE_TOKEN=pick-a-secret
OBJSTORE_NODE=node-1 go run ./cmd/objstore
```

| Setting | Default | Meaning |
|---|---|---|
| `OBJSTORE_NODE` | required | This node's name. Unique, and never changes |
| `OBJSTORE_TOKEN` | required | Secret that clients must send |
| `OBJSTORE_ADDR` | `127.0.0.1:9400` | Address to listen on |
| `OBJSTORE_DATA_DIR` | `data` | Folder for blobs and the database |
| `OBJSTORE_MAX_BYTES` | `2000000000` | Cap on the space the data folder may use |

## Use

```bash
AUTH="Authorization: Bearer $OBJSTORE_TOKEN"
curl -H "$AUTH" -T cat.jpg localhost:9400/o/photos/cat.jpg          # upload
curl -H "$AUTH" localhost:9400/o/photos/cat.jpg -o copy.jpg         # download
curl -H "$AUTH" "localhost:9400/o/photos?prefix=cat"                # list
curl -H "$AUTH" -X DELETE localhost:9400/o/photos/cat.jpg           # delete
```

## Test

```bash
go test -race ./...
```
