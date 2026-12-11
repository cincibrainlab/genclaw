# Synthetic scheduler capacity fixture

`TestCapacityFixtureBoundedBurst` runs the real job manager with fake blocking
runners and temporary persisted jobs. No model, network, downloads, real user
data, or installed service is exercised.

Run with vendored dependencies:

```sh
GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local go test -mod=vendor -race ./pkg/routing -run '^TestCapacityFixtureBoundedBurst$' -count=3 -v -timeout=60s
```

The explicit fixture uses two running slots, eight queued slots and twelve
distinct submitting users. It requires ten admissions, two overload rejections,
two running/eight queued while held, no concurrency breach and full completion.
It prints p50/p95 submission-to-run and submission-to-runner-return milliseconds.
These are synthetic runner timings, not provider latency or durable finalization
latency. The 300-enrolled-user scenario label does not simulate 300 active users.

These values are test inputs, not recommended production limits. The fixture
does not measure representative CPU, RSS, PIDs, disk, model quotas or multi-GB
analysis/download demand. Selecting production budgets still requires an
approved release/service inventory and representative workload measurements.
