# Build log

One entry per session.

## 2026-12-22: Repo setup

- **Built:** Go module, folder layout, Makefile, README and docs stubs.
- **Broke:** nothing yet.
- **Learned:** _(yours to fill in)_

## 2026-12-27: Stage 1, first slice

- **Built:** WAL with CRC-checked records and fsync on every append; recovery
  that cuts a torn tail and refuses mid-log corruption; in-memory store
  (map + RWMutex) rebuilt from the WAL; HTTP API; `faultfs` power-loss
  simulator; tests for all of it.
- **Decided:** no in-memory queue before the log. It adds no durability (a crash
  loses the queue too). What protects data is replying OK only after fsync.
  The queue idea comes back later as group commit, for speed.
- **Broke (on purpose):** commented out `Sync()` in `Append`; the power-loss
  test failed with 0 of 3 records, while the faultfs self-test still passed.
- **Also:** Dockerfile and GitHub Actions CI; module renamed to match the repo.
- **Learned:** _(yours to fill in)_
