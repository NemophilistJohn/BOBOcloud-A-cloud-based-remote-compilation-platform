# Resource governance evidence

This folder contains the checked-in summaries used by the bilingual README figures. The CSV files keep the measurements auditable, while the plot script can regenerate both PNGs with Python and Matplotlib.

## What changed

### 3.2.0 admission and CPU accounting

- The retired global Docker-count cap is no longer part of admission. Docker start concurrency and the per-image idle pool remain bounded so cold-start pressure and cache growth stay controlled.
- CPU demand is recorded as a shared demand signal. It is not charged as an exclusive reservation that blocks every other workload when a container is idle. Docker and process CPU ceilings still apply to the work that is actually runnable.
- Memory, PIDs, temporary bytes, inodes, devices, and slots remain charged in one atomic lease. The lease is held through process, container, mount, and cleanup completion.
- Admission combines workload weights, owner/project fairness, FIFO within a project, fit-aware selection, cancellation, timeouts, and aging.

### 3.2.1 adaptive memory

The controller is conservative and opt-in. It is enabled only when an administrator supplies a verified cgroup v2 workload parent. Each Docker workload is admitted against its hard memory ceiling, then the leaf receives `memory.high` and `memory.max` when the parent allows those controls. The predictor uses an opaque project/entry key, bounded recent observations, kernel peak and event counters, and a seven-day retention window.

Successful stable runs can lower the soft line first, then lower later hard reservations in steps while retaining headroom. A failed or unknown observation breaks confidence. A leaf OOM immediately restores the configured hard ceiling, raises the soft line from the measured tail, and requires fresh successful runs before another reduction. This is reverse correction, not a promise that a sampled value can prevent an instantaneous burst.

The deployed server at `81.70.51.43` is running 3.2.1 with static fallback. Its administrator has not provisioned the required parent slice, so adaptive `memory.high`/`memory.max` learning is deliberately inactive there. Normal atomic admission and shared CPU governance remain active. The test host used for the cgroup experiment did have a verified parent and exercised the adaptive path.

## Measured improvement

The repository does not contain a clean server 3.1 baseline. The historical server source available for a controlled comparison is 3.0.2, and the admission A/B run compares 3.0.2 with 3.2.0. The desktop source is 3.1.0, but that client number must not be used as the old server number.

In the same 2-core, approximately 4 GiB test environment:

| Scenario | 3.0.2 | 3.2.0 | Observed change |
| --- | ---: | ---: | --- |
| Four LSP + four Python runs | 0/12 | 12/12 | Queue timeouts removed in this sample |
| Three LSP + one Python run | 0/3 | 3/3 | Queue timeouts removed in this sample |
| Four concurrent C++ runs | 12/12, 10.38 s median | 12/12, 7.53 s | 27.5% lower successful-run median |
| One C++ run | 3/3, 5.55 s median | 3/3, 3.99 s | 28.1% lower successful-run median |
| 1 GiB node, two LSP + two Python with 128 MB expected reservation | not available | 6/6, 5.09 s median | Explicit smaller admission demand completed |

The comparison used three repetitions per scenario and is evidence for this host and workload shape, not a hardware-normalized benchmark. The 1 GiB memory case still timed out when it retained the old 384 MiB expected reservation. Lowering the expected reservation to 128 MB changed admission, which demonstrates why a truthful workload profile matters.

The independent 3.2.1 reverse-correction run used 63 fresh Docker cgroups. It completed 62 runs and intentionally forced one OOM. The learned hard reservation moved from 512 MiB to about 129.4 MiB after stable 90.46 MB peaks, persisted across a service restart, and immediately rebounded to 512 MiB after the intentional 400 MiB OOM. The successful retry reached a 406.8 MiB peak under the restored ceiling. These numbers demonstrate recovery behavior and lower idle reservations, not a guarantee against arbitrary bursts.

![BOBOCLOUD resource governance evidence](resource-governance-en.png)

Regenerate the figures with:

```powershell
python docs/resource-governance/plot_benchmarks.py
```

## Files

- [`benchmark-data.csv`](benchmark-data.csv) contains the compact admission comparison used in the top panels.
- [`policy-comparison.csv`](policy-comparison.csv) contains the 42-task cgroup policy comparison used in the lower-right panel.
- [`memory-learning.csv`](memory-learning.csv) contains the selected reverse-correction checkpoints.
- [`backend-ab-summary.csv`](backend-ab-summary.csv) preserves the complete grouped A/B summary, including warm LSP and failure rows.
- [`reverse-correction.csv`](reverse-correction.csv) preserves the per-cgroup kernel summary for all 63 adaptive runs.
- [`resource-governance-en.png`](resource-governance-en.png) and [`resource-governance-zh-CN.png`](resource-governance-zh-CN.png) are generated figures.

The complete request/event traces remain in the local experiment archive under `output/backend-ab-20261201/` and `output/reverse-v321/`. They are intentionally not copied into the repository because the request traces include high-cardinality session and cgroup identifiers.


The older server ran first and page caches were retained. C++ timing includes cache and run-order effects. The 63-run series used the integration build before the final page-alignment and PSI changes.
