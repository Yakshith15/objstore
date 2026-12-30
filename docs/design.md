# objstore: design

Status: approved 2026-12-30. Updated as building teaches us more.

objstore stores files, serves them back, and keeps copies on up to three machines.
It is a learning project and never holds the only copy of real data.

![Overview](diagrams/overview.svg)

Diagrams are editable: open the `.excalidraw` file beside each `.svg` at
excalidraw.com.

## Decisions

### D1. Any node accepts writes (multi-leader)

- **Why:** no node is special, so any one of three can fail and writes continue.
- **Cost:** a read from another node can be stale, and two nodes can accept
  conflicting writes to the same key, so we need a conflict rule.
- **Alternative:** a single leader. Simpler, with no write conflicts, but writes
  stop when the leader is down.

### D2. `201` means durable on a majority of nodes (quorum writes)

With 3 nodes, a write needs 2: the node that accepted it and at least one peer. Both
have it safely on disk before the client sees `201`. This covers uploads, deletes and
restores.

1. Save locally: blob, row and outbox to-dos.
2. Send to all peers at once, through the outbox worker.
3. When the first peer confirms, return `201`. The other peer catches up through its
   to-do.
4. If no peer confirms within a time limit, return `503`.

- **Why:** an acknowledged write survives losing any one node, disk included.
- **Cost:** every write waits for a peer, and a node that can't reach any peer can't
  accept writes.
- **A `503` means "not confirmed", not "undone":** the write is already saved locally,
  may be visible there, and may still spread. Retrying is safe; at worst it adds a
  second version of the same bytes.
- **Reads stay local:** they are fast and work without peers, but can be stale. Reading
  from 2 of 3 nodes would always include one that has the newest acknowledged write;
  that could be added later.
- **Cluster size is a setting:** with 1 node the majority is 1, with 2 or 3 nodes it
  is 2. The homelab starts with 1, so it has no quorum protection until more machines
  join.
- **Alternative:** acknowledge after one node and copy later. Faster, and works alone,
  but losing that disk before the copy finishes loses the write.

### D3. Tombstones are kept for 30 days

A delete is recorded as a tombstone so that offline peers can learn about it.

- **Why:** if a tombstone expires before a peer returns, the peer's old copy
  looks like a new file and the deleted object is resurrected.
- **Rule:** a peer away for more than 30 days can't simply rejoin. It first sends
  the writes it never replicated, then rebuilds from a healthy node.
- **Alternative:** keep tombstones forever. Simpler, but metadata never stops
  growing.

### D4. Design limits

3 nodes, 5 GB per object, 100,000 objects. These decide how simple listing and
repair can be. They are what the design can handle, not what we store: the homelab is
capped at 2 GB in total (D13), and tests use small files.

## 1. Failure model and guarantees

| Failure | What we promise |
|---|---|
| Process crash | No acknowledged write is lost; no partial object is ever visible |
| Power loss | Same, provided the disk honours `fsync` |
| Disk full | The upload fails cleanly; existing objects stay readable |
| Peer offline or network cut | Nodes that can reach a majority accept writes; a cut-off node returns `503` but still serves reads. All converge after reconnecting |
| Duplicate or reordered messages | Same final state (idempotency) |
| Wrong clock | Nodes still agree on a winner, though maybe not the one a human would call latest |
| Bit rot | Detected by checksum; repaired from a good copy, if one exists |
| Whole disk lost | Rebuilt from a peer; no acknowledged write is lost with 2 or 3 nodes |

Not covered: malicious nodes, a stolen token, losing every copy at once.

What clients can expect:

- On one node, you always read your own completed writes.
- On another node, you may briefly see older data (eventual consistency).
- If two nodes take writes to the same key without seeing each other's, all nodes
  pick the same winner. The loser is kept as an old version until its retention period ends.

## 2. Write path

1. Stream the body into a file in `tmp/` (same filesystem as `blobs/`), computing
   the SHA-256 along the way.
2. `fsync` the file.
3. `rename` it to its blob name.
4. `fsync` the destination directory.
5. Commit the SQLite row. The write becomes visible here, and only here.
6. Release the lock, wait for a peer to confirm (D2), then return `201`.

![Write path](diagrams/write-path.svg)

SQLite runs in WAL mode with `synchronous=FULL`, so a commit is on disk before we
reply. Each node has a storage cap, a setting that covers everything in its data folder:
blobs, temp files, quarantine and SQLite. An upload that would go over it is refused
with `507`. Uploads of unknown size are checked while streaming.

The blob always comes before the row. A crash between them leaves an orphan blob:
invisible to clients and removed later by garbage collection. The reverse order
could leave a row pointing at a blob that doesn't exist, and on an overwrite that
row would already have replaced the good version.

### D5. Blobs are immutable and named by their SHA-256 (content addressing)

`blobs/ab/ab12...` : one level of 256 folders, taken from the first two hex
characters and created at startup, so no folder gets huge.

- **Why:** the name doubles as the checksum, identical files are stored once, and
  replicating the same blob twice is harmless.
- **Size:** 64 hex characters as a filename; stored as 32 raw bytes in SQLite,
  about 3.2 MB per 100,000 rows before indexes.
- **Cost:** several rows can share one blob, so garbage collection must check that
  no row needs it before deleting.
- **Alternative:** random IDs. Simpler cleanup, but no deduplication, and the name
  says nothing about the content.

### D6. A lock keeps uploads and garbage collection apart

The garbage collector (GC) deletes blobs that no row mentions. Without a lock, it
could delete a blob between an upload's rename and its commit, losing an
acknowledged write.

- **Upload** holds the lock from step 3 (rename) to step 5 (commit), not while
  streaming, so a slow upload blocks nobody.
- **GC** holds the lock while it checks that no row mentions the blob *and*
  deletes it. Checking before taking the lock would bring the race back.
- **Form:** one `sync.RWMutex` per node. Uploads share the read side, so they
  don't block each other; GC takes the write side, one blob at a time.
- **Alternative:** a lock per blob hash. Uploads of other blobs never wait for GC,
  but there is more code to get wrong.

## 3. Metadata: versions and deletes

One row per version of an object. The highest version is the current one.

| Column | Meaning |
|---|---|
| `bucket`, `key`, `version` | Primary key. See D11 for how versions are numbered |
| `deleted` | 1 if this row is a tombstone |
| `blob_hash` | 32 raw bytes; empty for a tombstone. Indexed, because GC searches by it |
| `size`, `content_type` | Returned by `GET` and `HEAD` |
| `created_at` | When this version was written; used for display and expiry |

### D7. Rows are only added or expired, never edited

- **Upload** adds a row pointing to a blob.
- **Delete** adds a tombstone row. `GET` sees it as the highest version: `404`.
- **Undo or restore** adds a row pointing to the older blob. No bytes are copied.
- **Why:** a given version means the same thing on every node, so syncing means
  copying over the rows a node is missing.
- **Alternative:** a flag flipped in place. Fewer rows, but two nodes can hold
  different contents for the same version with no way to tell which is newer.

### D8. Expiry after 30 days

- A replaced version expires 30 days after the version that replaced it was
  written. The current version of a live object never expires.
- A tombstone that is still the highest version expires after 30 days, in the same
  transaction as every older row of that key. Removing the tombstone alone would
  make the older version current again and resurrect the file.
- Expiry only removes rows. GC then deletes blobs that no row mentions.

## 4. Read path, listing and scrubbing

**GET and HEAD**

1. Find the highest version of the key. No row, or a tombstone: `404`.
2. Open the blob. If it's missing, return `500` (not `404`: the object should
   exist) and mark it for repair. If expiry and GC removed the version between
   steps 1 and 2, look the key up again first.
3. Send the bytes with the SHA-256 as the `ETag`. `Range` requests get a `206`.

A full download is hashed as it is sent. The last chunk is held back until the
hash matches; on a mismatch the connection is cut, so the client sees a failed
download instead of a complete but corrupt file.

**Listing**

`GET /o/{bucket}?prefix=&after=` returns live objects in key order, up to 1,000
per page. The next page starts after the last key seen, rather than at a row
number, so uploads and deletes between pages don't shift the results.

### D9. A background scrubber finds bit rot

It re-reads every blob about once a month, at a limited speed, and compares its
hash with its name. A bad blob is moved to `quarantine/` and fetched again from a
peer.

- **Cost:** a range read can't be checked against a whole-file hash, so a damaged
  slice could be served before the scrubber finds it.
- **Alternative:** a hash per 4 MB chunk. Every slice could be checked, but there
  is more to store and more code.
- **Related rule:** an upload always renames its fresh copy into place, even if
  that blob already exists. This also heals a blob that had gone bad.

## 5. Replication

### D10. Changes reach peers through an outbox

The outbox is a to-do list in SQLite: one row per peer per new version, saved in
the same transaction as the version itself. A saved change can't lose its to-do.

![Replication](diagrams/replication.svg)

A background worker handles each to-do. It starts at once, because the client is
waiting for the first peer to confirm (D2):

1. Send the version row to the peer.
2. If the peer already has the blob, or the row is a tombstone, it saves the row
   and replies "got it". Otherwise it asks for the bytes.
3. If asked, send the row and the bytes in one request. The peer uses the normal
   write path, including the lock and the hash check, then replies "got it".
4. Remove the to-do. On any failure, add 1 to `attempts` and try again later, with
   a growing, capped delay.

- **Resending is harmless (idempotent):** the same bytes get the same blob name,
  and a version row the peer already has is ignored, not added twice.
- **Order doesn't matter:** the highest version wins whichever arrives first.
- **No forwarding:** the node that accepted a write sends it to every peer. Peers
  don't pass it on, so changes can't loop. Repair covers anything missed.
- **To-dos never fail permanently,** but one is dropped once its version expires.
- **Alternative:** send to peers directly after saving. Simpler, but a crash or an
  offline peer means the change is forgotten.

## 6. Conflicts

### D11. Last writer wins, using a hybrid logical clock (HLC)

A version is `(time in ms, counter, node name)`, compared in that order. Every node
compares the same way, so every node picks the same winner. The loser stays as an
old version until it expires.

Each node remembers the highest version it has made or received (`last`), stored in
SQLite so a restart doesn't forget it.

- **New write or delete:** if my clock is ahead of `last`, use my clock with
  counter 0. Otherwise use the time in `last` with its counter plus 1. This happens
  inside the SQLite write transaction, so two writes can't get the same version.
- **Row received from a peer:** raise `last` to its version if that is higher.

So a write always beats everything its node had already seen, even when clocks are
wrong.

- **Limit:** if neither node had seen the other's write, the later clock wins, and
  a wrong clock can pick the "wrong" one. The loser can be restored for 30 days.
- **Guard:** a version more than 24 hours ahead of the receiver's clock is refused
  and logged, so one badly wrong clock can't drag every node into the future. The
  sender keeps retrying.
- **Alternatives:** plain clock time, which loses newer writes when a clock is
  fast; vector clocks, which detect true conflicts but leave someone to resolve
  them.

## 7. Repair

### D12. Nodes compare summaries once an hour

The outbox handles normal copying. Repair catches what it missed, such as a
restored disk or a bug. This is called anti-entropy.

1. Each node sorts its version rows into 256 groups by a hash of bucket and key,
   and computes one digest per group.
2. Two nodes compare the 256 digests. Matching groups are skipped.
3. For groups that differ, they swap lists of versions, and each fetches the rows
   and blobs it lacks through the normal write path.

Repair also fetches blobs that are missing or in quarantine. Expired rows are left
out of digests and never fetched, so repair can't bring back an expired delete.

- **Alternative:** a full Merkle tree. It narrows differences down in more steps,
  which isn't needed for 100,000 objects.

**Rejoining after a long absence.** Each node records when it last synced with each
peer. After more than 30 days apart, the returning node sends its unsent writes. Once
a healthy peer has confirmed all of them, it clears its version rows and fetches them
again. GC is paused meanwhile, so blobs it already has aren't deleted and downloaded
twice. A node with a new, empty disk only does the fetching. `/readyz` fails until the rebuild finishes, so
the node takes no client traffic meanwhile.

## 8. API

| Request | Result |
|---|---|
| `PUT /o/{bucket}/{key...}` | `201`, `ETag` is the SHA-256 |
| `GET /o/{bucket}/{key...}` | `200`, or `206` for a `Range` request |
| `HEAD /o/{bucket}/{key...}` | Size, type, `ETag` |
| `DELETE /o/{bucket}/{key...}` | `204`, also if there is nothing to delete |
| `GET /o/{bucket}?prefix=&after=` | One page of live objects, JSON |
| `GET /versions/{bucket}/{key...}` | All kept versions, JSON |
| `POST /restore/{bucket}/{key...}?version=` | Adds a new version pointing to the old blob |
| `GET /healthz`, `/readyz` | Process is up; node can take traffic |

Clients send a bearer token. Peers use `/internal/...` with a different token. Both
tokens come from environment variables and never go in git.

## 9. Deployment

### D13. Data lives on the homelab SSD (ext4)

- **Why not the HDD:** it is NTFS through `ntfs-3g`. There, `fsync` works, but
  renaming over an existing file is not atomic and we found no journaling of our
  writes, so power loss could damage the filesystem. The disk also holds
  irreplaceable data that crash tests must stay away from.
- **Cost:** less space. The storage cap is **2 GB** here, because the SSD is shared
  with k3s and the other apps and this project only needs small test files.
- **Side effect:** deleted and replaced files count towards the cap until they expire
  after 30 days. The retention period is a setting, so tests can use a short one.
- **Later:** an ext4 partition on the HDD. The data folder is a setting, so moving
  means copying the files and changing one path.

### D14. Named `objstore`, in a public repo

Public avoids extra tokens for Argo CD and GHCR, and lets the blog link to the code.

- **Image:** one static Go binary (no CGO) on a distroless base, built for amd64 and
  arm64 by GitHub Actions and pushed to GHCR.
- **Cluster:** Kustomize manifests, deployed by Argo CD with `prune: false`. Image
  Updater picks up new builds.
- **Pod:** one replica with the `Recreate` strategy, because two processes must never
  share one data folder. Pinned with a nodeSelector, on a `local-path` volume, with a
  100 MB memory target.
- **Network:** a LoadBalancer Service on port 9400, reachable only over Tailscale.
- **Peers:** a list of names and addresses in the config. The cluster has one node
  today, so replication is first tested with several local containers. The second
  laptop joins later. The phone can only be a peer if the owner allows it to listen
  on more than `127.0.0.1`.

## 10. Testing

| Test | Must hold |
|---|---|
| Many uploads to one key at once | One winner, every version intact |
| Client disconnects mid-upload | No object visible, temp file cleaned up |
| `kill -9` during uploads | Every `201` is still readable with the right hash |
| **Power loss:** hard-stop a VM during uploads | Same. `kill -9` can't show this, because the OS keeps unsynced data in memory |
| GC running during repeated uploads and deletes | No row ever points to a missing blob |
| Tombstone expiry | A deleted file never comes back |
| Clock one hour fast | A later write that saw the earlier one wins |
| One of three nodes offline, then back | Writes succeed meanwhile, then the outbox drains |
| Node cut off from both peers | Writes return `503`, reads still work, no `201` is ever sent |
| Accepting node destroyed right after a `201` | The write is still on another node |
| Flip a byte in a blob | Scrubber finds it, repair replaces it |
| Storage cap reached, using a tiny cap | `507`, existing objects still readable |
| Disk really full, using a tiny throwaway volume | Upload fails cleanly, existing objects still readable |

**Chaos test:** three nodes take random uploads and deletes while a script kills
nodes, cuts the network and fills disks. After it stops and repair runs, all nodes
must hold identical versions and hashes, and no write that got a `201` may be missing.
It never runs on the homelab.

### D15. Multi-node tests run on iximiuz Labs VMs

| Where | What runs there |
|---|---|
| Mac | Unit tests, and quick three-node tests with local processes |
| iximiuz Labs, MiniLAN (4 VMs on one network) | Chaos test: three nodes plus one VM that sends traffic and checks results |
| iximiuz Labs, one bare VM | Power-loss test, using its Reset button, which doesn't let the OS save anything first |
| Homelab | Only the deployed app |

- **Why:** separate kernels, disks and network, and nothing of value to break.
- **Limit:** Reset wipes the VM's memory, so it shows whether we call `fsync` in the
  right places. It can't show whether a physical disk keeps its promises.
- **Rule:** everything is set up by script and results are copied off, because the VMs
  are temporary.

## 11. Who builds what

| Part | Writes it |
|---|---|
| Write path and blob store | Owner |
| Version clock and conflict rule | Owner |
| Replication worker and quorum wait | Owner |
| HTTP server, schema, listing, GC, scrubber, repair | Claude |
| Tests, container, CI, manifests | Claude |

Claude reviews the owner's parts, and the owner can take over any other part.
