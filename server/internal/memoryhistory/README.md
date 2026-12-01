# Conservative reverse memory correction

`Observation` reports reliable measured cgroup peak, actual high/max, successful
completion and high/OOM events. Missing peaks must be zero. StartedAt is lease
start UnixNano. ObserveRun and legacy Observe share bounded hashed-key storage;
version-1 snapshots remain compatible. Legacy data never authorizes reduction.

Cold high and hard both equal ceiling. Class/legacy evidence may initialize high
with 50 percent or 32 MiB headroom; hard remains ceiling. Exact-key successful
runs probe high downward by at most one eighth after three runs at unchanged
limits. The target is the largest retained unexpired peak plus one 4096-byte
page, bounded by caller floor/ceiling. This reaches close to the actual kernel
peak without deliberately pushing below it.

Hard reduction requires four consecutive trustworthy successful near-high
measurements (within 1/16 peak or a page), or successful high-event contacts.
Contact survives changes in high. Hard changes reset its probe. Each decrease
is at most one eighth and cannot cross high or the recent-tail headroom guard:
peak plus max(50 percent peak, 32 MiB). Failed, unknown, legacy and OOM samples
break consecutive confidence. Successful high contacts do not erase learning.

OOM restores hard to ceiling and high to at least measured tail+page or 1.5
its old value. OOM tail evidence is inflated 50 percent. Runs started before
that OOM cannot contribute or override rebound; four fresh successful runs at
restored ceiling are needed before the OOM barrier clears. Older lease-start
completions cannot replace newer observations. Callers must supply StartedAt to
permit post-OOM recovery. Policy floor/ceiling changes invalidate old run
confidence. TTL expiry, sample/key eviction and snapshot limits remain bounded.

If caller floor is above the measured peak, successful samples at that floor also qualify as contact evidence; the predictor never probes below caller floor.
