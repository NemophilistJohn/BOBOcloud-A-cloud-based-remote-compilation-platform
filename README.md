# BOBOCLOUD

<p align="right"><strong>English</strong> | <a href="README.zh-CN.md">简体中文</a></p>

BOBOCLOUD is a self-hosted cloud development workbench: an Electron desktop editor keeps the project on the developer's computer, while a Go service provides Linux execution, Docker runtimes, dependency environments, tasks, terminals, language intelligence, debugging, collaboration, and resource governance. The current source identifies the client as **3.1.0** and the server as **3.2.1**.

**Keep your source locally. Bring the toolchain to the cloud.** Open a normal project folder, choose a server runtime, and run, inspect, debug, or extend it from one desktop workbench. You can use the local editor without a cloud account; a connected service supplies the remote capabilities.

Documentation refreshed against the current source on **2026-12-01**. The English and [Chinese](README.zh-CN.md) editions follow the same structure. Plugin API: **1.12.0**. Available images, adapters, quotas, and optional plugins depend on your deployment.

The editor is useful before a server is connected. You can open a folder, edit with Monaco, search, inspect Problems, and configure the workbench locally. Run, Debug, cloud terminals, project dependencies, teams, and server storage become available only after a compatible BOBOCLOUD service is selected.

| I want to... | Read this first |
| --- | --- |
| Edit and run a project | [For desktop users](#for-desktop-users) |
| Understand project dependencies and caches | [Project Dependency Center](#project-dependency-center) and [Cache model](#cache-model) |
| Operate a compilation host | [For server operators](#for-server-operators) |
| Build a plugin | [For plugin developers](#for-plugin-developers) |
| Change BOBOCLOUD itself | [For contributors](#for-contributors) |

![Real BOBOCLOUD workbench, Cloud Forge theme](docs/media/live-workbench-en.png)

### See a real project

![Cloud execution and completion tour](docs/media/cloud-tour-en.gif)

This edited recording uses a new, isolated demonstration project and a real authenticated service, in **Cloud Forge**. It shows module completion and a cloud run; pauses are shortened, so the GIF is not a latency benchmark. [Reproduce the project](examples/cloud-tour/README.md) · [Media provenance](docs/media/README.md).

| Read next | Who it helps |
| --- | --- |
| [Beginner walkthrough](docs/getting-started.en.md) | First launch, connecting, first run, dependencies, debugging, and common mistakes. |
| [Performance and architecture](docs/performance-and-architecture.en.md) | What is cached, why it helps, isolation boundaries, evidence, and limitations. |
| [Beginner onboarding proposal](docs/onboarding-design.en.md) | Proposed guided first run, connection diagnostics, and lifecycle integration; not implemented. |
| [Plugin quick start](docs/plugin-quickstart.en.md) | Package a real example, understand permissions, choose the right extension surface. |
| [Contributing](CONTRIBUTING.md) | Find an owning module, select useful tests, submit a focused change. |


## 3.0.0 — invitation links and secure first connection

The desktop and server are now **3.0.0**. A single public installer supports self-hosted servers; company-specific builds are not required. The editor-area Welcome page selects English, Simplified Chinese or Japanese, verifies an invitation and its pinned self-signed TLS certificate, previews the server, and opens the appropriate login or registration flow. Local editing remains available without an account.

## 3.0.2 — account management and invitation workspace

Open **Account management** from the avatar menu to see the accounts authorized on this installation, with the active account first. Hover or keyboard-focus an account to reveal sign-out, switch and removal icons. Signing out ends its application session while preserving device authorization; selecting a saved account signs it back in without sharing credentials with another account. Switching first closes the old account's workspace, run, synchronization, debug, terminal and collaboration context. The split add tile accepts either an existing account's device link or an administrator's registration invitation, and opening or cancelling this flow preserves the active account.

Removing an account revokes this installation's device authorization before deleting its local credential. The server atomically blocks removal of the account's last authorized device. A removed device needs a fresh one-use device invitation to sign in again; an existing active installation migrates automatically. Device authorizations survive logout independently of expiring login sessions, remain inside the desktop main process and encrypted local storage, and are revoked alongside other devices when the account is disabled, deleted or its password is reset.

The invitation workspace separates active links and history, distinguishes registration, device and administrator-claim links, shows creator and claim metadata, and presents generated links in a compact copy card. Creation is single-flight, only active links offer revocation, repeated revocation is idempotent, and terminal invitation history is bounded. The personal center's **History** page now includes expandable run records below the heatmap; the topbar uses compact Run/Debug icons.

## 3.0.1 — administrator claim and device management

New servers create an unclaimed administrator and a one-time local claim link. The administrator sets a password after opening the link; the link contains no password. Upgrades preserve the existing administrator password. Personal Center now groups profile, trusted devices and activity; users can create a new-device sign-in link and revoke old sessions, while administrators can review invitation status and expiry. New text is included in the English, Simplified Chinese and Japanese default language packs.

- **Administrator claim:** a new installation creates an unclaimed BOBOCLOUD root account and a 24-hour, one-use `admin-claim.link` in the service directory. Opening it lets the administrator set the account password; no password is stored in the link or generated into a credential file. Existing installations retain their stored BOBOCLOUD root password and are not forced through first-run claiming. Previewing never consumes the link; a successful claim invalidates it and removes the file. Expired unclaimed links are renewed on restart.
- **Join links:** administrators issue one-use registration links. Root may explicitly grant ordinary restricted SFTP or the configured high-privilege system-root SSH connection. A normal administrator cannot grant root SSH or administrator roles. Used, expired and revoked links cannot register another account.
- **Another device:** the signed-in account can issue a one-use device link. It carries server trust and binds the receiving login to that same account; it cannot change the account's synchronization privileges. Each login gets its own revocable application session, backed by an independently revocable device authorization in 3.0.2. The last authorized device is protected from removal; signing in from a removed installation requires a new device link.
- **Restricted synchronization:** existing rclone/SFTP remains the data transport. Port `3103` is a new SFTP-only endpoint; `bobocloud` plus the application's session token authenticates it. It provides no shell, SSH command execution or forwarding. Every filesystem operation, including reads/writes on already opened handles, revalidates the account/session and current team membership, workspace generation and collaboration mode. Linux enforces beneath-root, no-symlink/no-cross-mount access and rejects multiply linked files.
- **Teams:** a restricted user can sync personal workspaces and their own current worktrees in every authorized team. Joining a team needs no credential reissue; removal, project deletion or mode changes invalidate stale paths. Realtime collaboration remains on authenticated WebSockets; canonical room data, Git internals, analysis copies and retired worktree generations are never exposed through restricted SFTP.

Links contain only the server endpoint, **public TLS certificate fingerprint** and a random one-use token in the URL fragment. TLS private keys and Linux passwords are never embedded in URLs. After account authentication, main retrieves the selected SFTP credential over pinned HTTPS and keeps it out of renderer previews. With root SSH selected, consuming a link does **not** rotate or revoke the shared Linux password; operators must rotate it separately if it leaks. Application logout/disable immediately blocks restricted SFTP, but cannot revoke a copied system-root password.

Server settings added in 3.0:

| Setting / environment | Purpose |
| --- | --- |
| `public_host` / `BOBOCLOUD_PUBLIC_HOST` | Address users can reach; set this for NAT/public servers. |
| `sync_sftp_port` / `BOBOCLOUD_SYNC_SFTP_PORT` | Restricted SFTP listener, default `3103`; permit it in the host and cloud firewall. |
| `enrollment_file` / `BOBOCLOUD_ENROLLMENT_FILE` | Protected local root-claim output; default is beside the server executable. Production uses the private state directory and a local shortcut. |
| `root_ssh_credential_file` / `BOBOCLOUD_ROOT_SSH_CREDENTIAL_FILE` | Optional protected JSON containing `host`, `port`, `user` (`root`), `password` and verified OpenSSH `hostKey`. Supply explicitly at deployment; Linux cannot recover a plaintext root password from its password hash. Without this file, root uses restricted sync and high-privilege invitations are unavailable. |

The credential JSON must be a regular, non-symlink file, owner-only or `root:bobocloud` `0640`; never commit it. Existing TLS identity certificates and keys are preserved. A previously plaintext standalone server automatically creates a ten-year self-signed root under `data/tls`. Self-signed installations use short-lived serving certificates that renew automatically under that same pinned identity; clients can return after years offline without receiving earlier renewals, while the root remains valid. Upgrade clients before enabling the new server behavior; older clients pin only the presented certificate. External CA certificates remain operator-managed, and identity replacement still requires a fresh trusted link. See [TLS renewal and upgrade notes](docs/tls-renewal.md).

The short `INV-...` registration endpoints and anonymous `auth_mode=single` executable mode are retired. Existing multi-user accounts, passwords, projects and teams are preserved. Change an explicitly single-user installation to multi-user and migrate its workspaces before starting 3.x; the server refuses to silently reinterpret that data. Multi-user programmatic API keys remain separate from the retired anonymous mode. Enrollment writes a durable reservation before account/session changes; interrupted cross-store claims fail closed and may require a newly issued link, rather than replaying an uncertain transaction.

## 3.2.0–3.2.1 — resource governance and adaptive memory

The server no longer uses a global Docker-count ceiling as a proxy for host capacity. Docker start concurrency and per-image idle pools remain bounded, while one atomic resource lease accounts for memory, PIDs, temporary storage, inodes, devices, and slots through cleanup. CPU is recorded as shareable demand rather than an exclusive reservation, so idle containers do not consume the whole CPU ledger. Runnable processes still respect their Docker and process CPU ceilings.

Admission is a bounded fair queue. Workload weights, owner/project fairness, project FIFO, fit-aware selection, cancellation, timeouts, and aging determine who runs next. The queue can delay work when memory, PIDs, storage, or another real capacity is unavailable. It does not reject a task merely because other containers exist.

3.2.1 adds conservative cgroup v2 memory learning. A verified workload parent is required before `memory.high` and adaptive `memory.max` are used. Successful stable runs lower the soft line first and then reduce later hard reservations in bounded steps. A failed or unknown observation breaks confidence. A leaf OOM restores the configured ceiling and requires fresh successful runs before another reduction. Without the administrator-provisioned parent, the server fails closed to static limits. The deployed 3.2.1 server at `81.70.51.43` is currently in that static fallback because the parent slice has not been provisioned.

The checked-in comparison is a real 3.0.2 versus 3.2.0 server A/B run. The repository does not contain a clean 3.1 server baseline, so the desktop's 3.1.0 number is not presented as a server version. On the same approximately 2-core, 4 GiB test node, four LSP plus four Python runs improved from **0/12** to **12/12**, three LSP plus one Python improved from **0/3** to **3/3**, and four concurrent C++ runs kept **12/12** success while the median fell from **10.38 s** to **7.53 s**. The independent 3.2.1 experiment completed **62/63** fresh cgroups, reduced a learned hard reservation from **512 MiB** to **129.4 MiB** after stable peaks, retained the value across restart, and restored **512 MiB** immediately after an intentional OOM.

![BOBOCLOUD resource governance evidence](docs/resource-governance/resource-governance-en.png)

The Chinese figure and the auditable summaries are in [resource governance evidence](docs/resource-governance/README.en.md). The complete local experiment archives remain outside Git because their request traces contain high-cardinality session and cgroup identifiers.


## Why BOBOCLOUD

| Everyday problem | Implemented behavior | What you gain |
| --- | --- | --- |
| Every computer needs the same compiler and packages | Server-selected Docker runtimes; local source stays in an ordinary folder | A lightweight client workflow across different development computers. |
| Installing packages fixes execution but leaves intelligence behind | Run, LSP, and DAP can independently read the same immutable dependency generation | A consistent dependency identity across execution, analysis, and debugging. |
| Remote completion feels cold or keeps moving | A unified completion path, import catalogs, module summaries, learned ranking, and idle warmup | Early name suggestions and stable selection while semantic analysis catches up. |
| Opening a large folder freezes the editor | Lazy directory expansion, bounded background file indexing, input throttling, and stale-result rejection | Work starts before a full workspace scan finishes. |
| The same project compiles repeatedly | Project-scoped incremental state and eligible build-artifact reuse | Less repeated compiler work; the program still executes on every run. |
| One busy account blocks a shared host | Resource leases and a bounded fair queue across workload, owner, and project | Predictable admission, cancellation, cleanup, and observable resource pressure. |
| A successful run is hard to reproduce | Run IDs, runtime and argument metadata, final state, and retained output | A record you can inspect and compare instead of relying on a disappearing console. |
| Useful extensions need too much privilege | Verified packages, isolated Workers/views, narrow host brokers | Git, document previews, notebooks, and Agents without giving a plugin arbitrary Electron access. |

These are implementation properties, not a claim that every remote operation is faster than a local IDE. Network latency, cold images, language-server startup, project size, and host contention still matter. The [performance guide](docs/performance-and-architecture.en.md) links each claim to source and explains how to measure it.

## The mental model

BOBOCLOUD deliberately separates source ownership from execution ownership.

| Workspace mode | Source of truth | Execution | What to remember |
| --- | --- | --- | --- |
| Local editing | A folder on this computer | None | Editing does not require an account or server. |
| Personal cloud project | The local folder, synchronized to the service through rclone/SFTP | A selected Docker runtime, or the server-host `Local` runtime | Local files remain authoritative; cloud results are returned to them. |
| Team project | A Git-backed worktree and branch managed by the service | A selected server runtime | Membership, branch state, locks, and team lifecycle rules are authoritative. |

`Local` is the name of a server runtime. It means “run directly on the Linux host without Docker”; it never means “run on the Electron user's computer.” Project tasks and interactive cloud terminals require Docker.

A normal personal-project run follows one observable lifecycle:

```text
save dirty editor buffers
  -> synchronize the local workspace over rclone/SFTP
  -> request runCode or runTask over HTTP(S) :3100
  -> receive a run identity and attach to WebSocket :3101/ws
  -> enter bounded fair admission and acquire a resource lease
  -> resolve the project dependency generation
  -> copy an isolated workspace and acquire/create a runtime container
  -> compile and run an argv-only server plan
  -> stream output, diagnostics, phases, and artifacts
  -> return artifacts to the local workspace
  -> recycle/remove the container and release every lease
```

The run is bound to server, account, workspace identity, project scope, and lifecycle generation. Stop, sign-out, workspace switch, server replacement, and window close invalidate late responses and clean up their transports instead of letting an old result appear in a new project.

## For desktop users

### Install and start the client

Development currently targets Node.js 22 in CI. Install Node.js/npm and Git, clone this repository, then install the Electron project:

```powershell
git clone https://github.com/NemophilistJohn/BOBOcloud-A-cloud-based-remote-compilation-platform.git
Set-Location BOBOcloud-A-cloud-based-remote-compilation-platform
npm ci --prefix client
npm start
```

`npm start` builds the development renderer and launches Electron. The pre-start hook prepares the app-managed rclone binary. BOBOCLOUD uses its bundled rclone by default; the Server settings drop-down may discover a system `PATH` copy, but selecting an external executable requires a main-process risk confirmation and the selected bytes are copied into content-addressed app storage before use.

Platform packages are produced with `npm run build:win`, `npm run build:mac`, or `npm run build:linux` on a suitable build host. Release packages should be audited with `npm run audit:release`; the audit rejects local credentials, settings, workspaces, auth state, and development-only files.

### First launch and connection

The first launch opens the Welcome page inside the editor area. Select your language, paste the invitation from your administrator or another signed-in device, and check the verified server overview. Confirm the connection to continue through the welcome animation, then register for a join link or log in for a root-claim/device link. Self-signed TLS trust and the selected SFTP credentials are configured automatically.

Choosing **Continue with local editing** dismisses Welcome without creating a fake connection. You can reopen Welcome from the command palette; Server settings remain available for advanced manual configuration and diagnostics. The old single-user API-key control is retired.

Server, authentication, and AI settings live in Electron's user-data directory for the current OS account. When Electron `safeStorage` is available, they are stored in an encrypted envelope and readable legacy profiles are migrated. If OS-backed encryption is unavailable, the codec falls back to ordinary JSON: this is not an unconditional encryption guarantee. Protect the OS account and never publish the profile directory. Plugin-local storage is not a credential vault.

### A first successful run

1. Open a folder and select a source file. Explorer gives cloud synchronization, Git/SCM, and diagnostic state separate visual lanes.
2. Select a compatible runtime in the title bar. Runtime availability always comes from the active server's `serverInfo` descriptor.
3. Press Run. BOBOCLOUD saves open buffers, synchronizes a personal workspace, asks the service to run it, and attaches to the returned stream.
4. Read the compact phase output. Setup, queue, cache, Docker, compile, run, artifact, and result messages are grouped instead of exposing internal shell setup as ordinary output.
5. Stop when needed. Cancellation propagates through the WebSocket, process/container owner, dependency readers, and resource lease.

Build-only targets return an artifact without attempting to execute a foreign binary. A successful run can also return explicitly collected files to the project.

### Languages and runtime catalog

The built-in server catalog contains these runtime families. A deployment advertises only what its current configuration and Docker/toolkit inventory can actually provide.

| Language | Runtime IDs |
| --- | --- |
| Python | `python:3.9`, `python:3.10`, `python:3.11`, `python:3.12`, `python:3.13` |
| Java | `java:11`, `java:17`, `java:21` |
| C | `c:11`, `c:13` |
| C++ | `cpp:11`, `cpp:13` |
| Go | `go:1.21`, `go:1.23` |
| Rust | `rust:1.75`, `rust:1.82` |
| Node.js | `node:20`, `node:22` |

The server selects a fixed language implementation and builds a structured execution plan. Runtime, source path, work directory, environment fields, compile arguments, run arguments, output limits, and target are validated independently. A renderer-provided arbitrary shell command is not the execution contract.

### Cross-compilation and artifacts

Compiled languages expose target choices only where the server has a verified toolchain:

| Target | Languages | Result |
| --- | --- | --- |
| `linux-x86_64` | C, C++, Go, Rust | Native Linux artifact that can run in its selected runtime. |
| `linux-arm64` | C, C++, Go, Rust | Build-only ARM64 Linux artifact. |
| `windows-x86_64` | C, C++, Go, Rust | Build-only Windows artifact. |
| `cortex-m4` | C, C++ | Build-only bare-metal/RTOS ELF artifact. |

C/C++ and Rust cross targets use versioned `cross-toolkit` images; Go uses its supported cross environment. Python, Java, and Node.js do not expose cross-build presets. Cortex-M Rust is not advertised because a real embedded Rust project must own its target, linker, and `no_std` configuration.

## Project Dependency Center

![Project Dependency Center](docs/media/live-dependencies-en.png)

The Environment activity contains two related views:

- **Status** explains the selected runtime, detected manifests, exact installed inventory when available, missing/unknown declarations, LSP evidence, and repair actions.
- **Dependencies** is the Project Dependency Center. It searches an ecosystem catalog, shows installed direct and transitive packages, and performs durable project changes.

The dependency center is not a writable shared folder. It is a transactional front end to project-lock dependency storage. A supported change follows this path:

```text
capture workspace/server/user/runtime revision
  -> resolve exact runtime image identity and patch language version
  -> query the selected catalog source
  -> choose a compatible stable version (or an explicit version)
  -> create a reviewed manifest/lock plan and operation id
  -> compare-and-swap local dependency files
  -> synchronize those files
  -> quiesce affected LSP/DAP readers
  -> install into a staged server generation
  -> verify exact inventory
  -> atomically publish the generation
  -> commit the local file transaction and refresh analysis
```

If the transport becomes uncertain after apply begins, the client reconciles the same operation id instead of blindly repeating an install. A failed or cancelled install keeps the last good generation. A local manifest is rolled back only when the user has not edited it since the transaction began.

### Python packages

Package Center for personal Python projects works when the server advertises dependency management, the project uses a Docker Python runtime, and cache scope is `project-lock`.

- One successfully parsed `requirements*.txt` within the supported project scan depth is managed at a time. A root `requirements.txt` is preferred; when several files exist the user must select one, and conflicting declarations of the same package across files are rejected. If none exists, a safe first install can create the root `requirements.txt`.
- The Docker image is inspected without starting a container to resolve the concrete interpreter patch version and immutable image identity. Version selection therefore follows Python 3.x.y rather than only the `python:3.x` label.
- Search is exact-name oriented. The example server configuration contains official PyPI plus optional TUNA and Aliyun mirrors.
- Install, update, remove, reinstall, and recovery preserve unrelated requirement lines and comments.
- Environment markers, hash-locked continuations, local/path links, unsafe options, symlink manifests, path escapes, and ambiguous multiple requirements files are rejected rather than approximately rewritten.

LSP missing-import diagnostics may suggest a package when the exact inventory is temporarily unavailable, but they remain fallback evidence. The published generation inventory is the installed truth.

### Node.js packages: npm and pnpm

Node projects use their project-root `package.json` plus exactly one supported lock strategy:

- npm uses `package-lock.json` and materializes with `npm ci`;
- pnpm uses `pnpm-lock.yaml` and a server-pinned pnpm toolchain;
- `packageManager` and existing lockfiles are used to detect the manager; conflicting npm/pnpm evidence is rejected;
- runtime, development, and optional dependency scopes are kept distinct;
- official npm and a configured mirror such as npmmirror can be selected;
- package metadata includes engine compatibility, dist-tags, prereleases, deprecation state, and direct/transitive inventory.

A pnpm project's declared version must match the server policy (`package_node_pnpm_version`, `10.32.1` in the example). The service resolves the new lockfile before presenting the multi-file local transaction, then installs with a frozen lock. npm/pnpm install scripts are controlled by `package_node_install_scripts`; disabling scripts changes the dependency materialization identity rather than silently reusing an incompatible generation.

Workspaces/monorepos, Yarn, Bun, `npm-shrinkwrap.json`, mixed lockfiles, and non-root Node manifests are not managed by this release. They can still be edited as project files, but the dependency center will not claim transactional support.

### Terminal package commands

The cloud terminal and the visual dependency center share one durable package pipeline for eligible personal projects. Simple direct commands such as `pip install/uninstall`, `python -m pip install`, `npm install/uninstall`, and `pnpm add/remove` are intercepted by a session shim, parsed as structured package intents, confirmed by the client, and applied through the same plan, local-file transaction, exact inventory, and generation publication workflow.

Read-only package-manager commands continue to the real tool. Complex flags, scripts, links, manager mismatches, ambiguous invocations, and attempts to bypass the project manager are refused with an explanation and should be handled by editing the project manifest deliberately. Other terminal filesystem changes remain isolated to the terminal snapshot and disappear when it closes.

### Environment status

![Environment Center](docs/media/live-environment-en.png)

Environment status merges four different kinds of evidence without pretending they are equivalent:

1. manifest declarations;
2. the currently bound immutable cache generation and its exact inventory;
3. selected runtime/image compatibility;
4. language-server diagnostics as a fallback signal.

Duplicate reports for the same missing dependency are coalesced. Repair, rebuild, index refresh, and cache cleanup actions are revision-bound, so a project change invalidates an old plan. The cloud-resources/storage view lists project cache records, byte/file usage, current and historical generations, activity, and protected/in-use state. CRUD operates on complete catalog records and filesystem generations together; it never removes only a directory or only database metadata.

## Editor, tasks, language intelligence, and debugging

### Project tasks

Task definitions are read as JSONC in this order, with a later task of the same `label` replacing the earlier one:

1. `.vscode/tasks.json`
2. `.bobocloud/tasks.json`

The current subset supports schema `2.0.0`, `shell` and `process` tasks, Linux overrides, dependency graphs in parallel or sequence order, `cwd`, `env`, structured arguments, Build/Test/Run/custom groups, rerun, `reevaluateOnRerun`, controlled problem matchers, and common reveal/echo/focus/clear presentation choices.

Variable resolution is deliberately bounded:

- file and workspace variables come from the active workspace;
- `${input:*}` supports `promptString` (including password input) and `pickString`;
- `${command:*}` accepts only BOBOCLOUD's allowlisted active-file, relative-file, and workspace-folder commands;
- `${config:*}` reads only the supported settings subset;
- `${env:*}`, extension task providers, automatic `runOn: folderOpen`, background readiness protocols, and arbitrary command resolvers are not supported.

Cloud tasks require Docker. They do not fall back to the server-host `Local` runtime.

### Workspace settings

`.vscode/settings.json` is parsed as JSONC by Electron main. It must remain inside the active workspace, cannot be a symlink, and is limited to 256 KiB. Supported settings include tab size/spacing, wrapping, rulers, whitespace, minimap, bracket-pair colorization, language-specific overrides, safe file associations, and boolean `files.exclude` globs. Unsupported settings are ignored and reported; conditional exclude objects are not interpreted.

### Large workspaces and Quick Open

Opening a workspace reads its immediate directory entries; expanding a folder requests a bounded child page instead of recursively constructing the whole tree. Watcher and scan budgets are explicit. This is useful for projects containing generated folders or thousands of source files, while also making partial coverage visible rather than claiming a complete scan.

**Quick Open** builds a file index asynchronously, yields between renderer batches, and waits **80 ms** after input before filtering. Existing tree entries remain usable while indexing continues. Root/identity/generation checks reject results from a project you have already left. The 80 ms value is an implementation throttle, not an end-to-end search-time guarantee.

### LSP

Language intelligence is a separate service from debugging. The desktop defaults to the dedicated WebSocket listener at `:3101/lsp`; the service also mounts `/lsp` on the HTTP listener for deployments that route it there. Configure the actual listener/reverse proxy and its TLS policy; an HTTP port is not automatically a working WebSocket endpoint. The catalog covers Rust, Go, C/C++, Java, Python, JavaScript/TypeScript, HTML, CSS/SCSS/Less, JSON/JSONC, YAML, and shell files when their configured toolkit entries are available.

Language servers run with a read-only workspace projection, a writable private analysis cache, bounded messages, session limits, CPU/memory limits, and no network by default. Client-visible `bobocloud-lsp` URIs hide server paths. LSP may acquire a read lease on the project's published dependencies, but its analysis cache is never shared with DAP.

**Choose analysis depth and cache behavior separately.** Local, Standard, and Full select the analysis service/policy. The three modes below control client dependency summaries and background work:

| Completion cache strategy | What happens | Choose it when |
| --- | --- | --- |
| **On demand** | Discover importable names, then request public API names only for modules you use. | You prefer minimal background traffic or are on a constrained server. |
| **Smart** (default) | Add idle prewarming for imports in the active document. | You want the normal balance of early suggestions and background cost. |
| **Project** | Progressively warm dependency/module summaries during idle periods, including discoverable child modules. | A larger project benefits from more work before you reach a new API. |

Disk persistence is an independent switch. Session summaries still work without it. Small configured disk budgets are allowed; the old 30 MiB gate is gone. Records and memory have separate size/count limits, eviction, identity validation, and coverage flags. Project mode is aggressive **within those bounds**, not an unlimited scan of all source or all packages.

```mermaid
flowchart LR
  Input["Cursor + document + imports"] --> Merge["One completion coordinator"]
  Local["Local rules / current symbols"] --> Merge
  Catalog["Import catalog / module summaries"] --> Merge
  Semantic["Remote LSP semantic results"] --> Merge
  History["Accepted choices + stable manual usage"] --> Rank["Context-aware ranking"]
  Merge --> Rank --> Popup["Stable suggestion list"]
  Idle["Idle: Smart / Project warmup"] --> Catalog
```

- **Import discovery:** a name such as `numpy` comes from verified dependency mounts or the selected runtime image, rather than a hard-coded “popular packages” list. A package must exist in that environment; installing it on the desktop alone does not install it remotely.
- **Learning:** explicit acceptance is a strong signal; repeated, stable manual use is a weaker signal. `import numpy as np` normalizes the receiver, so writing `np.array(...)` can influence later `np.a` ranking. Preferences are scoped by account/workspace/language/receiver, decay with time, and can be disabled or cleared. Raw source is not saved in learning records.
- **Selection stability:** background summary pages do not repeatedly reopen a populated popup. A first semantic result can merge new matching choices before user interaction; navigation, dismissal, confirmation, or pointer selection protects the current choice. New input naturally uses updated data.
- **Yielding:** idle prewarming pauses around typing, runs, debugging, synchronization, and workspace transitions. Resource pressure backs off instead of persisting a temporary empty catalog. File switches and temporary disconnections retain summaries only for the same verified identity; opaque unfinished cursors restart after a new transport session.
- **Different language adapters:** Python static exports/re-exports; Node/TypeScript package declarations and exports; Go public declarations; Rust public crate declarations; Java package/class names; C/C++ include names and simple prototypes. These are deliberately different levels of coverage. Binary/dynamic APIs, advanced C++ types, macros, Java methods, and semantic references remain language-server work.

![Three completion strategies in the real application](docs/media/live-lsp-settings-en.png)

![Real NumPy completion after environment and analyzer warmup](docs/media/live-numpy-completion-en.png)

There is no “all libraries are fully indexed” promise. Cold or dynamically generated APIs may still need the analyzer. See [LSP behavior and regression baseline](docs/lsp-functional-baseline.md) and [performance details](docs/performance-and-architecture.en.md).

### DAP

Launch configurations merge `.vscode/launch.json` and `.bobocloud/launch.json`; later configurations with the same `name` win. Only `request: "launch"` is supported, with a built-in current-file configuration as a fallback.

| Language | Runtime | Adapter |
| --- | --- | --- |
| Python | 3.9-3.13 | debugpy 1.8.16 |
| Go | 1.21, 1.23 | Delve 1.24.2 |
| Node.js | 20, 22 | vscode-js-debug 1.102.0 with authenticated child-session routing on `:3102` |

The Debug view provides call stacks, variables, watches, console evaluation, continue/pause/step/restart/stop, line and column breakpoints, conditions, hit counts, logpoints, exception filters, and requested-versus-verified locations when the adapter supports them. `preLaunchTask` and `postDebugTask` use the same project task engine.

Attach, compound configurations, debuggee stdin, launch-time inputs, and dynamic `${input:*}`/`${command:*}`/`${config:*}`/`${env:*}` expansion inside launch configurations are not implemented. See the [DAP server guide](docs/dap-server.md).

### Output and Problems

Run output remains live over the WebSocket. The server retains only a configurable tail ring (`run_output_retained_bytes`) for results/history and inserts an explicit omission marker when old retained bytes are evicted; the limit does not intentionally truncate the live stream. Problems map compiler/task diagnostics back to source files and coexist with LSP diagnostics without treating every analyzer message as an installed-package fact.

The title-bar **Run history** action lets you select a recorded run and inspect its run ID, target, runtime, language, workspace, optional branch/arguments, start/end times, exit status, and retained output; the output can be copied. It is an execution record, not a complete source snapshot or a promise that a past dependency environment can be reconstructed forever. History is retention-limited, and omitted output is labeled.

![A real demonstration run record; unrelated account history is excluded](docs/media/live-history-en.png)

## Terminal, accounts, and teams

### Cloud terminal

The terminal is an authenticated, Electron-main-owned WebSocket session at `/terminal`; `/term` remains a compatibility alias. It requires Docker and receives an isolated `/workspace` copy. Binary output, input, stop, progress-line control sequences, and multiline-paste confirmation are supported. Initial columns and rows are applied when the shell starts and the local xterm view can fit its panel, but the current server advertises `resize: false`: changing the live remote PTY size is not yet supported.

Idle lifetime, absolute lifetime, frame size, bandwidth, workspace-copy bytes, and copy timeout are bounded by server configuration. Closing the terminal tears down its process and container. Only recognized package intents can leave a durable dependency transaction as described above; ordinary files created in the terminal are not synchronized back.

### Accounts and administration

The service supports single-user and multi-user modes. Multi-user mode adds invitation registration, token sessions, user profiles, public IDs, avatars, compile activity, root/admin/member roles, per-user limits, and audit records. Administrators can manage invitations, roles, disabled accounts, password resets, quota/rate policy, and deletion. Root-specific protection and in-use cleanup rules remain server-owned.

### Team projects

Team projects are server-side Git worktrees. The current workflow includes invitations and membership, branch creation/history, commit and push, comparison, merge preparation, conflict resolution, and merge completion. Short renewable advisory file locks coordinate edits but do not replace Git conflict handling. Branch-changing operations are serialized and lifecycle-bound.

Desktop 2.9.0 / server 2.6.0 add an optional **Live collaboration** mode. An administrator switches a clean, published branch from the project card. Members edit shared text without file locks, see named/avatar cursors, use selective undo, and share execution output, stdin and Stop. Switching away retains editor presence for ten seconds; disconnected sessions expire after sixty seconds. Deletion requests collect current editors' consent and expire after three minutes. Explicit Git checkpoints and quota-checked personal snapshots remain available; automatic personal backup pauses until normal mode resumes. Disabling exports the canonical snapshot to Git before changing mode.

The split action in the editor's upper-right corner or `Ctrl+\` copies the current view to the right. Both text panes edit the same file with independent cursors and scrolling. A repeated plugin view shows a preview that activates the original view on click, preserving its draft and session. Choose a different tab for either pane to work on two files. Focus selects the save, run, outline and completion target. Notebook 1.3.6 supports host versions `>=2.8.1`. In live mode Notebook files use JSON editing, and cloud terminals/legacy Git writes are unavailable. See [realtime collaboration and its limits](docs/realtime-collaboration.en.md) and the [server protocol](server/REALTIME.md).

The official local SCM plugin described below is a different feature: it serves Git repositories in a local desktop workspace through a bounded Electron broker. It does not read or synchronize a team cloud worktree.

## Cache model

“Cache” is not one shared bag of files. Each layer has its own identity, retention policy, and correctness boundary. Changing a source file, dependency generation, runtime image, or account invalidates the layers that depend on it.

BOBOCLOUD uses one cataloged cache-v2 layout, but keeps cache domains separate because they have different correctness rules.

| Domain | Identity and purpose | Reuse rule |
| --- | --- | --- |
| Project dependencies | owner + stable project + immutable runtime fingerprint + language + manifest/lock digest + materialization policy | Immutable, exact, read-only generation shared by run/LSP/DAP readers of that same identity. |
| Personal incremental build | owner + workspace + runtime fingerprint + language + dependency digest + build target | Writable compiler state for the exact project/toolchain tuple. |
| Build-result reuse | normalized sources + runtime + dependency digest + compile command/workdir/environment | May skip compile steps, but always executes the run stage; stdout, exit code, input, and side effects are never replayed. |
| Team build/download cache | team + project + runtime/language/branch as appropriate | Speeds downloads and compiler targets; never defines the exact installed project inventory. |
| LSP analysis | language-server fingerprint + workspace/dependency projection | Private to LSP; not a debugger cache. |
| DAP adapter/session | adapter/runtime and debug lifecycle | Private to DAP; not an analyzer cache. |

Personal storage enforces real byte and file accounting, pre-reservation before mutation, maximum generations, protected/current readers and writers, and LRU eviction of eligible records. Deleting a cache invalidates idle containers that still reference it and removes filesystem plus metadata transactionally. The retired user-level dependency layout is not silently imported or displayed.

### Performance mechanisms you can verify

| Mechanism | Actual scope | Check it yourself |
| --- | --- | --- |
| Incremental build state | Reuses compiler state for an exact project/runtime/dependency/target identity. | Run a compiled example twice and inspect cache and compile phases. |
| Build-result reuse | Eligible source/plan-identical builds may reuse artifacts. Execution and side effects still happen. | Add observable runtime output; it must appear on every run even when compilation is reused. |
| Container reuse | Reuses an eligible, verified-reset container; cold starts and image pulls remain possible. | Expand infrastructure details and distinguish reuse, create, and pull stages. |
| Shared dependency readers | Run/LSP/DAP lease one published read-only generation. | Install through Package Center, then inspect environment inventory and refreshed analysis. |
| Completion summaries | Catalog first, module on demand, idle prewarm, bounded hot/durable records. | Compare first and later access to the same module and watch coverage/progress. |
| Bounded UI work | Lazy folders, background indexing, chunked processing, and cancellation. | Open a generated tree and type in Quick Open before indexing completes. |

For the completion-popup regression, a real Electron test observes **zero retriggers, zero hides, and zero shows** across six background pages without interaction and another six after manual selection; the first useful semantic response merges once without hiding/showing the widget. This verifies interaction stability in a controlled test, not performance under all network conditions. See [measurement and source references](docs/performance-and-architecture.en.md).

## AI assistance

![AI Control Center](docs/screenshots/ai-control-center.png)

This AI settings image is a local UI fixture with illustrative connection data, not a live model call or performance measurement. The cloud run, completion, dependency, and history images above are real-service captures.

Built-in Chat and inline completion are optional, independent workflows. Schema 4 keeps separate connections, selections, prompts, sampling parameters, and context budgets; connection metadata and model capabilities guide provider routing. OpenAI-compatible and Anthropic-style transports support streaming, cancellation, Chat/Completions/FIM routing, response limits, and explicit connection tests. Requests execute in Electron main. AI settings use the same OS-backed secret codec described above; some settings still reach the trusted workbench renderer, which is not a security boundary. Downloaded plugins do not receive raw keys: the official Agent uses opaque model references.

BOBOCLOUD 2.8.1 implements Plugin API **1.12.0**. The official AI Agent plugin opens an editor-sized tab with persistent sessions, Chat/Goal modes, provider-dependent reasoning choices, selected local `SKILL.md` files, context compaction, safe Markdown, streaming model calls, and structured workspace/process tools. Request approval, assisted approval, and unrestricted access modes change approval behavior but never remove permissions, workspace confinement, path/hash checks, process allowlists, quotas, or cancellation. Requested and provider-effective reasoning are distinct; a selector is not proof a provider supports every level.

The Agent is a desktop capability and adds no Go service endpoint. Downloaded orchestration runs in the isolated plugin Worker; credentials, canonical approvals, workspace-root and absolute-path resolution, writes, and `shell: false` processes stay in trusted Electron main. Generic MCP execution is not implemented. See [Local AI Agent plugin architecture](docs/ai-agent-plugin-architecture.md).

## Plugins and the official ecosystem

Extensions are installed from the verified marketplace or imported as `.boboplugin` ZIP archives. The host validates package shape, engine ranges, exact bytes, declared resources, and a complete per-file SHA-256 map before promotion. Activation code runs as one bundled ESM entry in an isolated Worker without DOM, Node.js, Electron, shell, environment variables, raw credentials, arbitrary filesystem access, or general networking.

The official ecosystem includes these separately maintained packages. Consult Marketplace for the versions currently published to your catalog; the compiler and plugin repositories release independently.

| Plugin | Repository | What it does and does not do |
| --- | --- | --- |
| `bobocloud.local-scm` | [BOBOCLOUD Compiler Git Integration Plugin](https://github.com/NemophilistJohn/BOBOCLOUD-Compiler-Git-Integration-Plugin-Official-) | Local-workspace Git status, initialization/clone, staging, commit, fetch/pull/push, branches, bounded history, and file decorations through the host Git broker. No cloud-workspace access, arbitrary shell, or hosted pull-request API. |
| `bobocloud.document-preview` | [BOBOCloud Document Preview](https://github.com/NemophilistJohn/bobocloud-document-preview) | Read-only Markdown, CSV/TSV, XLSX-family, PDF, Word OOXML, image, notebook, and ZIP-derived package previews in opaque-origin document views. It does not execute formulas, macros, notebook code, widgets, or embedded scripts. |
| `bobocloud.ai-agent` | [BOBOCLOUD AI Agent](https://github.com/NemophilistJohn/BOBOCloud-AI-Agent-plugin-offical) | Goal/chat orchestration, Skills, compaction, model calls, and approval-gated structured local tools. It never receives raw keys, absolute paths, shell access, or approval authority. |
| `bobocloud.notebook-preview` | [BOBOCloud Jupyter support](https://github.com/NemophilistJohn/BOBOCloud-Jupter-support) | A separate Python notebook editor/viewer with scoped save, analysis, and execution through host APIs. Requires a compatible API/runtime; the general preview plugin remains read-only. |

[BOBOCloud Marketplace Registry](https://github.com/NemophilistJohn/BOBOCloud-Marketplace-Registry) is the catalog, not an executable plugin bundle. Its chain is root registry -> official shard -> package index -> immutable version descriptor. Each layer pins the next by SHA-256; artifacts are limited to approved HTTPS hosts and are independently hashed before installation. Historical version descriptors are immutable, so a correction is published as a new semantic version.

“Official” identifies the publisher and review path. It does not bypass the sandbox or grant undeclared permissions.

## Architecture and security boundaries

```mermaid
flowchart LR
  subgraph Desktop["Electron desktop"]
    UI["Monaco workbench and plugin views"] --> Bridge["Validated preload API"] --> Main["Main-process controllers"]
    Main --> Sync["Managed rclone / SFTP"]
    Main --> Transport["Authenticated HTTP and WebSocket clients"]
    Worker["Isolated plugin Worker"] --> Broker["Permissioned host brokers"] --> Main
  end
  subgraph Service["Go service"]
    API["HTTP actions"] --> Identity["Auth, workspace and lifecycle identity"]
    Identity --> Admission["Resource governance and fair queue"]
    Admission --> Runtime["Docker pool or Local runner"]
    Admission --> Dependencies["Transactional project dependencies"]
    Admission --> LSP["LSP sessions and analysis cache"]
    Admission --> DAP["DAP sessions and adapter cache"]
    Identity --> Team["Teams, Git and locks"]
    Identity --> Data["BoltDB and managed files"]
  end
  Sync --> Service
  Transport --> API
```

The renderer is not a privilege boundary. Privileged filesystem, child-process, networking, rclone, package-transaction, and plugin-installation operations remain in Electron main behind explicit sender-bound IPC. Main persists credentials and uses them for transport, but the trusted application renderer currently reads some configured credentials; downloaded plugin Workers do not. `contextIsolation` is enabled, Node integration is disabled, new windows/webviews/permission requests are denied, and external HTTP(S) links are handed to the OS.

Renderer localization is a typed, lifecycle-owned service. Only the native host adapter reads the preload bridge and exposes a private `host.languagePacks` capability; the compatibility adapters register private `workbench.i18n` and `workbench.languagePacksPanel` services while projecting only the historical `BOBO.i18n` instance and three-method `BOBO.languagePacksPanel` facade. Language-pack DTOs are normalized at the renderer boundary, host change events are treated only as invalidation hints, and locale changes and panel renders use latest-wins commits so disposed or superseded requests cannot update the DOM. The panel owns and releases its DOM and localization subscriptions, and normalizes duplicate pack identifiers in linear time.

Renderer theme selection is a typed, lifecycle-owned private `workbench.theme` service with no preload capability. Its compatibility adapter projects only the historical seven-method `window.themeManager` facade and applies the saved theme synchronously before later workbench modules start. Theme summaries are defensive DTOs, change listeners are disposable and error-isolated, and each built-in Monaco theme is defined at most once per service lifetime.

Renderer confirmations use a typed, lifecycle-owned private `workbench.confirm` service. It preserves the historical lazy DOM, FIFO request queue, focus timing, selectors, and callable `BOBO.confirm` facade while giving boolean and details responses distinct TypeScript contracts. Platform disposal cancels timers, removes listeners and DOM, preserves a selection already made during closing, and fail-closes active or queued requests so no confirmation promise remains pending; downloaded plugins receive no confirmation service.

The rclone selector is also a typed, lifecycle-owned private workbench service. Its selection requests carry only sender-bound scan ids and opaque candidate ids; native confirmation, executable identity checks, content-addressed copying, and activation remain in Electron main. Scan and status updates use independent latest-wins epochs, renderer listeners are released with the platform lifecycle, and resize positioning is frame-coalesced without caching executable scans.

Plugin installation and Marketplace administration use a separate private `host.pluginManagement` capability. It carries the sanitized main-process DTOs and disposable change/menu subscriptions, while `host.pluginExtensions` remains limited to isolated extension-runtime startup and RPC. The renderer registers lifecycle-owned `workbench.pluginManagerUI` and `workbench.pluginDetails` services and exposes only their historical, narrower `BOBO` compatibility facades; downloaded plugins receive none of these management services.

The service validates authenticated owner, logical project, runtime, paths, limits, and operation identity before execution. Project workspaces are isolated copies; published dependency generations are read-only. LSP and DAP can read the same generation through separate leases, but they never share sessions, transports, analysis/debug caches, or protocol policy.

When TLS is enabled, all configured HTTP/WebSocket listeners require TLS 1.3 or later. The supplied production unit sets both `BOBOCLOUD_TLS_REQUIRED=true` and `BOBOCLOUD_TLS_ENABLED=true`, so a missing or downgraded certificate configuration fails closed. Do not expose the Docker socket, toolkit ports, Bolt files, dependency trees, or service data directory to clients.

## For server operators

### Host requirements

The service is intended for Linux. A practical host needs:

- Docker Engine and permission for the service account to manage its containers;
- enough CPU, memory, PIDs, disk bytes, and inodes for configured workload profiles and reserves;
- the runtime and optional LSP/DAP/cross-toolkit images the server should advertise;
- a writable BOBOCLOUD data directory on a local filesystem suitable for BoltDB and cache generations;
- SSH/SFTP access for personal workspace synchronization;
- Go only when building on the host (the deployment script cross-builds elsewhere);
- systemd when using the supplied unit.

The example deployment layout is:

```text
/root/cloudeEditor/
  bobocloud-server
  config.json
  compile_rules.json
  lsp_servers.json
  dap_adapters.json
  data/
```

`server/config.json` is a documented example, not a secret store. The binary writes defaults when no config exists, then applies supported `BOBOCLOUD_*` environment overrides. Keep real secrets in a mode-protected environment file such as `/etc/bobocloud/bobocloud.env`.

### Build and run from source

The server module targets Go 1.25. Build and test it from `server/`:

```bash
cd server
go mod download
go test ./...
go vet ./...
go build -trimpath -o bobocloud-server ./cmd/bobocloud
./bobocloud-server
```

The supplied unit is `server/deploy/bobocloud.service`. It uses `Type=simple`, runs as the dedicated non-root `bobocloud` account with the `docker` supplementary group, requires Docker and a protected environment file, forces TLS, applies systemd process restrictions, sends SIGTERM, gives graceful shutdown 30 seconds, restarts on failure, and sends output to journald while the application keeps its managed log. LSP/DAP dependency projection currently retains `CAP_SYS_ADMIN` and disables private mount namespaces so Docker can see validated bind anchors; replacing that capability with a small root-owned mount helper is the next hardening step.

### Configuration map

Review configuration by behavior instead of copying one host's numbers:

| Area | Important controls |
| --- | --- |
| Listeners and lifecycle | HTTP/WS ports, header/idle timeouts, maximum headers, shutdown grace, TLS certificate/key. |
| Authentication | single/multi mode, auth enablement, root password, admin API key, session and rate limits. |
| Docker | hot pool size, maximum concurrent Docker starts and idle containers per image, CPU/memory, pull mirrors/timeouts, network default, hardening, reset policy. |
| Resource governance | `auto`/`fixed`/`off`, detected or explicit capacities, reserves, workload profiles, global/owner/project/workload queue bounds, weights, timeouts, and aging. |
| Workspace/output | copy timeouts/byte limits, compile/run limits, retained output bytes, artifact constraints. |
| Cache-v2 | user byte/file quota, reservations, maximum dependency generations, incremental/build-result switches, team quota and cleanup. |
| Dependency center | source list/defaults, catalog limits, runtime metadata cache, plan/operation limits, Node install-script policy and pinned pnpm version. |
| LSP/DAP/terminal | enablement, manifests, concurrency, idle/absolute lifetime, bandwidth/messages, caches, CPU/memory, DAP network and child port. |
| Operations | log level/format, performance metric window, history retention, maintenance intervals. |

`resource_governance.mode: "auto"` detects Go runtime/cgroup v1 or v2 and target-filesystem capacity, then reserves host headroom. Positive explicit capacity fields override individual detected dimensions. `fixed` requires an explicit capacity model; `off` is the reviewed legacy fallback.

Docker runs, tasks and Docker-backed LSP can use a verified cgroup v2 workload parent. Each launch reserves its complete hard limit. Verified successful runs gradually probe the soft limit and only then reduce future hard reservations with peak headroom. A workload-local OOM restores the configured ceiling. Without parent configuration the server retains static limits. See the server deployment guide for delegation. History is limited to 1,024 hashed keys, 32 samples per key and seven days.

The central queue covers run, task, terminal, package, LSP, DAP, and maintenance work. It is bounded globally and by workload, owner, and project; it combines workload weights with owner/project round-robin, project FIFO, fit-aware selection, no barging, cancellation, timeout, drain wakeup, and aging against starvation. Leases reserve memory, PIDs, storage, inodes, slots, and declared devices through cleanup. CPU demand is reported separately. Linux schedules runnable processes within their configured runtime CPU ceilings. Memory admission checks the atomic reservation ledger and live Linux memory headroom, including effective cgroup limits and a host reserve. An explicit workload memory_mb sets its expected reservation in decimal MB. A zero value uses the runtime limit. Docker memory suffixes use powers of 1024.

### Network endpoints

| Listener | Path | Purpose |
| --- | --- | --- |
| HTTP(S) `:3100` | `POST /` | JSON action API for `serverInfo`, auth, runs, tasks, projects, environments, packages, administration, and teams. |
| HTTP(S) `:3100` | `GET /healthz` | Process liveness. |
| HTTP(S) `:3100` | `GET /readyz` | Dependency and service readiness. |
| WebSocket `:3100/lsp` | `/lsp` | Additional service route for configured proxies. |
| WebSocket `:3100/dap` | `/dap` | Additional service route for configured proxies. |
| WebSocket `:3101/ws` | `/ws` | Run attach, streaming output/input, artifacts, and cancellation. |
| WebSocket `:3101/terminal` | `/terminal` | Interactive terminal; `/term` is the compatibility alias. |
| WebSocket `:3101/lsp` | `/lsp` | Default desktop LSP listener. |
| WebSocket `:3101/dap` | `/dap` | Default desktop DAP listener. |
| WebSocket `:3102/dap-child` | `/dap-child` | Authenticated one-use Node debug child-session broker. |

Put these listeners behind an appropriate firewall/reverse proxy policy. The desktop must reach the advertised HTTP and WebSocket ports; rclone/SFTP also needs SSH. Internal Docker adapter ports must never be published as public APIs.

### Toolkits and runtime images

Optional toolkits build and verify independently:

```bash
cd server/deploy/lsp-toolkit && ./build.sh && ./verify.sh
cd ../dap-toolkit && ./build.sh && ./verify.sh
cd ../cross-toolkit && ./build.sh && ./verify.sh
```

Building one toolkit does not make another capability ready. `serverInfo` advertises a language server, debug adapter, or cross target only when its catalog entry and required image/tooling are available. Runtime Docker images are another separately managed dependency.

### Observability and diagnosis

Use checks in this order:

1. `/healthz`: the HTTP process responds.
2. `/readyz`: required storage/runtime services are ready.
3. `serverInfo`: the exact capability, runtime, protocol, endpoint, auth, and limit contract visible to a client.
4. structured logs and audit records: identity and lifecycle failures without unbounded output.
5. admin performance/resource views: queue admission, depth, capacity/usage, hot/idle pool hit, container creation, workspace copy, dependency resolution, compile, run, disk growth, cache hit samples, and LSP/DAP startup/mount/cleanup stages.

Metrics use closed low-cardinality dimensions and bounded windows for P50/P95/P99. The admin `getPerformanceMetrics` action exposes fixed stage names such as `queue.resource.wait`, `queue.docker.wait`, `docker.acquire`, `docker.pull`, `workspace.copy.*`, `cache.*`, `lsp.*`, and `dap.*`; each stage includes `p50_ms`, `p95_ms`, and `p99_ms`. Run history is bounded per user and keeps a bounded output tail plus an omission marker. A systemd `active` state alone does not prove Docker, storage, cache, LSP/DAP images, or every listener is usable.

### Reviewed deployment to 81.70.51.43

`server/deploy/Deploy-BoboCloudServer.ps1` is the reviewed Windows PowerShell path. Without `-Apply` it only cross-compiles Linux/amd64, validates the ELF identity and SHA-256, validates the systemd unit, and prints the intended remote paths.

```powershell
Set-Location server/deploy
.\Deploy-BoboCloudServer.ps1 `
  -Target production-81.70.51.43 `
  -Build `
  -Apply `
  -ConfirmTarget 81.70.51.43 `
  -RemoteCAFile /etc/bobocloud/tls/bobocloud.crt
```

Before every cross-build, the script removes prior local `server/release/bobocloud-server*` artifacts. During apply it takes a remote release lock, verifies uploaded hashes, stops the service, removes every prior top-level server binary, and installs exactly one `/root/cloudeEditor/bobocloud-server`. It does not create `.bak`, version-number binaries, or rollback snapshots. Rollback means rebuilding and deploying a known source revision.

A deployment is successful only after systemd, `/healthz`, `/readyz`, and `serverInfo` all pass. Production apply uses HTTPS and requires an explicit CA file; verification never falls back to `curl -k`. The release path creates/provisions `bobocloud`, validates Docker-socket access as that user, repairs existing state with symlink-safe ownership changes while the service is stopped, and leaves exactly one deployed binary. See [server deployment](server/deploy/README.md) for first-host setup and recovery details.

## Repository map

```text
.
|-- client/
|   |-- main.js                   Electron composition and lifecycle
|   |-- main/                     Privileged controllers and brokers
|   |-- preload.js                Explicit renderer IPC surface
|   |-- renderer/entry.js         Auditable renderer entry
|   |-- src/                      Workbench feature modules
|   |-- language-packs/           en, zh-CN, ja strings
|   |-- plugin-sdk/               Plugin API TypeScript declarations
|   |-- scripts/                  Build, release audit, screenshot tooling
|   `-- tests/                    Node contracts and Electron Playwright specs
|-- server/
|   |-- cmd/bobocloud/            Service composition and shutdown
|   |-- internal/handler/         HTTP/WebSocket product handlers
|   |-- internal/resourcecontrol/ Admission and bounded fair queue
|   |-- internal/resourcegovernor Capacity ledger and leases
|   |-- internal/hostresource/    Linux/cgroup/filesystem discovery
|   |-- internal/docker/          Container pool and reset/recycle lifecycle
|   |-- internal/cachev2/         Unified cache catalog
|   |-- internal/personalcache/   Dependencies, incremental and result cache
|   |-- internal/packagecatalog/  PyPI/npm metadata adapters
|   |-- internal/packageops/      Plans, persistence and transaction recovery
|   |-- internal/lsp/             Language-server lifecycle and cache
|   |-- internal/dap/             Debug-adapter lifecycle and cache
|   |-- internal/collab/          Teams, branches, Git and locks
|   |-- internal/auth/            Users, sessions, roles and invitations
|   |-- internal/storage/         BoltDB-backed records
|   |-- internal/metrics/         Bounded operational telemetry
|   `-- deploy/                   systemd, toolkits and release automation
|-- docs/                         Shared architecture and API documentation
|-- scripts/ci/                   Automatic test ownership/routing checks
`-- .github/workflows/ci.yml      Required GitHub Actions lanes and CI Gate
```

Generated renderer bundles under `client/renderer-dist/` must be rebuilt, never edited by hand. Root npm scripts are convenience forwarders to the client or Go module.

## For plugin developers

BOBOCLOUD desktop 2.8 implements [Plugin API](docs/plugin-api.md) `1.12.0` while retaining compatible API 1.x packages. A `.boboplugin` is a ZIP with `manifest.json` at its root:

- schema 1 contains one bundled ESM activation entry;
- schema 2 additionally allows only explicitly declared document-view entries/resources;
- `engines.bobocloud` and `engines.pluginApi` must both match;
- every non-manifest file appears exactly once in the SHA-256 integrity map;
- permissions form a hard capability ceiling and can be revoked individually;
- activation, command calls, models/tools/documents/Git/storage brokers, and deactivation are bounded and lifecycle-owned.

Start with the bilingual [plugin quick start](docs/plugin-quickstart.en.md), then use [plugin development](docs/plugin-development.md), the [Plugin API](docs/plugin-api.md), and the [TypeScript SDK](client/plugin-sdk/bobocloud-plugin.d.ts) as the contract. The official repositories above are focused examples of source-control, document-view, and Agent integrations. Marketplace publication must update the immutable version descriptor, package index, official shard, and root registry hash chain in that order.

Visible plugin text should ship English, Simplified Chinese, and Japanese catalogs. Test activation, disable/enable, permission revocation, resource disposal, package integrity, a clean install, and the real Electron surface the plugin contributes.

## For contributors

### Development setup

Install client dependencies once:

```powershell
npm ci --prefix client
```

Common focused commands from the repository root are:

```powershell
npm test
npm run build:renderer
npm run test:ui
npm --prefix client run test:ui:packages
npm run test:server
npm run test:server:race
go -C server vet ./...
node scripts/ci/verify-test-routing.mjs
```

UI tests build the renderer and drive the real Electron application with isolated user-data directories. Package Center has a separate gate because it exercises local-file transactions and server protocol fixtures. Shared renderer builds run serially on Windows.

### GitHub CI

`.github/workflows/ci.yml` runs on pushes and pull requests to `main`. Its required lanes cover:

- client Node contracts and a production renderer build;
- ordinary Go tests and vet;
- Linux race tests;
- privileged Linux mount/cache behavior;
- sharded core Electron UI tests;
- Project Dependency Center UI;
- official plugin compatibility;
- packaged-app onboarding;
- LSP/DAP/cross-toolkit contracts;
- Windows Go tests plus an offline deployment build/preflight;
- one stable `CI Gate` that requires every preceding lane.

`scripts/ci/verify-test-routing.mjs` owns discovery. A new hermetic Electron spec normally enters `core` automatically; package, privileged, platform-constrained, artifact-dependent, nested-module, or custom-runner tests must be assigned to a reviewed lane. CI is read-only with respect to deployment hosts and external accounts.

### Engineering rules that matter

- Trace the complete renderer -> preload -> Electron main -> service path before changing a workflow.
- Keep credentials, files, processes, networking, package mutations, plugin installation, and approvals in trusted owners.
- Use structured parsers and argv; do not introduce client-controlled shell interpolation.
- Add every visible or accessible string to English, Simplified Chinese, and Japanese catalogs.
- Keep LSP and DAP protocol/cache/lifecycle state separate.
- Bind asynchronous work to server, user, workspace, revision, and operation identity; reject late cross-context results.
- Test success, confirmation, cancellation, timeout, workspace/server/account change, transport uncertainty, rollback, restart recovery, and cleanup according to risk.
- Preserve unrelated work in a dirty worktree and stage only task-owned files.

### Refresh documentation screenshots

```powershell
npm run docs:screenshots
```

This command refreshes the legacy **fixture** images under `docs/screenshots/`; it does not produce the live-service evidence in this README. Current live recordings and privacy rules are documented in [media provenance](docs/media/README.md). Do not replace real service results with fixture output or label fixture timings as benchmarks.

## Current boundaries

- Local editing does not execute code; cloud features require a compatible service.
- The server-host `Local` runtime has weaker isolation than Docker and is never used for project tasks or terminals.
- The dependency center currently supports eligible personal Python and Node npm/pnpm projects only; not team dependencies, Yarn/Bun, Node workspaces, Go, Rust, Java, C/C++, or arbitrary manifest syntax.
- Only recognized terminal package intents are durable. Other terminal filesystem changes disappear at close.
- DAP supports launch for Python, Go, and Node.js, not attach, compounds, or debuggee stdin.
- Tasks, settings, launch files, and the Plugin API implement the documented subset rather than arbitrary VS Code extension behavior.
- Generic MCP runtime execution is not part of this release.
- At-rest encryption depends on OS-backed Electron safeStorage availability; plaintext fallback exists. Never publish a profile.
- Runtime/toolkit availability is deployment-specific; a catalog entry is not proof that its image exists on a host.

## License

The repository root [LICENSE](LICENSE) is Apache License 2.0. Third-party client dependencies, Go modules, plugin assets, language servers, debug adapters, and container images retain their own licenses and must be reviewed for redistribution.
