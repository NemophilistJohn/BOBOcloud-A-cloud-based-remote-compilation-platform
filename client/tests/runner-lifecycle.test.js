'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const test = require('node:test');
const vm = require('node:vm');

const runnerSource = fs.readFileSync(path.resolve(__dirname, '../src/runner.js'), 'utf8');

function deferred() {
  let resolve;
  let reject;
  const promise = new Promise((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
}

async function waitFor(predicate) {
  for (let attempt = 0; attempt < 20; attempt++) {
    if (predicate()) return;
    await Promise.resolve();
  }
  throw new Error('Timed out waiting for runner lifecycle state');
}

function loadRunner(overrides) {
  overrides = overrides || {};
  const workspaceRoot = 'C:\\workspace';
  const elements = {
    'run-code': { disabled: false, style: {} },
    'run-target-btn': { disabled: false, style: {} },
    'run-config-btn': { disabled: false, style: {} },
    'stop-code': { disabled: false, style: {} },
    'stdin-input-row': { style: { display: 'none' } },
    'stdin-input': { value: '', style: {}, focus() {} },
    'stdin-manual': { disabled: true },
    'stdin-countdown': { hidden: true },
    'panel-output': { setAttribute() {}, focus() { focusedElement = 'panel-output'; } },
    'output-tab': { focus() { focusedElement = 'output-tab'; } }
  };
  let focusedElement = null;
  const document = {
    getElementById(id) { return elements[id] || null; },
    querySelector(selector) { return selector === '#panel-tabs .panel-tab[data-panel="output"]' ? elements['output-tab'] : null; }
  };
  const state = Object.assign({
    workspaceRoot,
    workspaceIdentity: 7,
    workspaceGeneration: 3,
    runIdentityEpoch: 0,
    serverSettings: { ip: 'compiler.example', user: 'tester' },
    auth: { mode: 'single' },
    tabs: [],
    activeTabPath: null,
    activeRunContext: null,
    activeRunSocket: null,
    activeRunId: null,
    activeRunCancelled: false,
    artifactInflight: new Map(),
    setupCommands: [],
    selectedRuntime: 'node:20',
    collaboration: { current: null },
    workspaceChangeVersion: 1,
    lastSyncedVersion: 1
  }, overrides.state || {});
  const outputs = [];
  const outputCalls = [];
  const apiCalls = [];
  const api = Object.assign({
    setArtifactRunContext(payload) {
      apiCalls.push(payload);
      return Promise.resolve(true);
    },
    saveProjectName() { return Promise.resolve(true); },
    calculateDirSize() { return Promise.resolve({ size: 0 }); },
    saveArtifact() { return Promise.resolve(true); },
    readTree() { return Promise.resolve(null); },
    readServerSettings() { return Promise.resolve(state.serverSettings); }
  }, overrides.api || {});
  const suppliedRclone = overrides.BOBO && overrides.BOBO.rclone;
  const BOBO = Object.assign({
    state,
    updateRunOutput(message, options) {
      outputs.push(String(message));
      outputCalls.push({ message: String(message), options: options || null });
    },
    clearRunOutput() {},
    projectKey() { return 'workspace-key'; },
    cloudFeaturePolicy: { evaluate() { return { available: true, state: 'legacy', reason: '' }; } },
    runConfig: {
      languageForFile(filePath) {
        return /\.js$/i.test(filePath) ? 'javascript' : null;
      },
      getArgs() { return { compileArgs: [], runArgs: [] }; }
    }
  }, overrides.BOBO || {});
  BOBO.rclone = Object.assign({
    async prepareWorkspace(request) {
      const result = BOBO.sendToServer
        ? await BOBO.sendToServer('checkFolder', request, { quiet: true })
        : { success: true };
      return Object.assign({}, result, { remoteGrantId: 'test-remote-grant' });
    },
    async sync() { return { success: true }; },
    async cancelAll() { return { cancelled: 0 }; }
  }, suppliedRclone || {});

  let webSocketConstructions = 0;
  const webSockets = [];
  function FakeWebSocket(url) {
    webSocketConstructions += 1;
    webSockets.push(this);
    this.url = url;
    this.readyState = 0;
    this.close = function() { this.readyState = 3; };
    this.send = function() {};
  }
  FakeWebSocket.OPEN = 1;

  const windowObject = { BOBO, api };
  vm.runInNewContext(runnerSource, {
    window: windowObject,
    document,
    WebSocket: FakeWebSocket,
    location: { protocol: 'http:' },
    crypto: { randomUUID: () => 'run-id-1' },
    Date,
    Map,
    Promise,
    JSON,
    console,
    setTimeout,
    clearTimeout,
    setInterval,
    clearInterval
  }, { filename: 'src/runner.js' });

  return {
    BOBO: windowObject.BOBO,
    state,
    elements,
    outputs,
    outputCalls,
    apiCalls,
    webSockets,
    focusedElement: () => focusedElement,
    webSocketConstructions: () => webSocketConstructions
  };
}

test('shared project tasks use canonical room runs without personal sync and settle real results', async () => {
  let listener;
  let submitted;
  let cancelled = 0;
  const fixture = loadRunner({ BOBO: {
    sendToServer() { throw new Error('Shared tasks must not use legacy upload/run'); },
    rclone: { sync() { throw new Error('Shared tasks must not upload personal copies'); } },
    realtime: {
      isActive: () => true,
      async runTask(task, onEvent) { submitted = task; listener = onEvent; return true; },
      async stop() { cancelled++; }
    }
  } });
  const task = { schemaVersion: 1, label: 'Shared build', kind: 'build',
    steps: [{ id: 'build', label: 'Build', kind: 'build', type: 'process', argv: ['build'], cwd: '', env: {}, dependsOn: [] }] };
  const handle = fixture.BOBO.runner.startProjectTaskExecution(task);
  await waitFor(() => Boolean(listener));
  assert.equal(submitted.label, task.label);
  listener({ type: 'result', success: true, returncode: 0, runId: 'shared-run' });
  const result = await handle.completion;
  assert.equal(result.success, true);
  assert.equal(result.runId, 'shared-run');
  assert.equal(fixture.webSocketConstructions(), 0);
  const second = fixture.BOBO.runner.startProjectTaskExecution(task);
  await waitFor(() => second.getState().state === 'running');
  await second.cancel();
  assert.equal(cancelled, 1);
  assert.equal((await second.completion).cancelled, true);
});

test('leaving a shared task settles its local handle without stopping the room process', async () => {
  let started = false;
  let stopped = false;
  const fixture = loadRunner({ BOBO: { realtime: {
    isActive: () => true,
    async runTask() { started = true; return true; },
    async stop() { stopped = true; }
  } } });
  const handle = fixture.BOBO.runner.startProjectTaskExecution({ label: 'Shared', steps: [] });
  await waitFor(() => started);
  await fixture.BOBO.runner.prepareWorkspaceLeave();
  assert.equal((await handle.completion).cancelled, true);
  assert.equal(stopped, false);
});

test('shared workspace auto-sync and pre-run sync never prepare rclone, and toolbar sync saves a personal snapshot', async () => {
  const negotiation = deferred();
  let active = false;
  let prepares = 0;
  let snapshots = 0;
  const fixture = loadRunner({ BOBO: {
    rclone: { async prepareWorkspace() { prepares++; throw new Error('Unexpected rclone prepare'); } },
    realtime: {
      isActive: () => active,
      resolveSyncMode: () => negotiation.promise,
      async syncPersonal() { snapshots++; return true; }
    }
  } });
  const background = fixture.BOBO.runner.syncWithServer();
  assert.equal(prepares, 0);
  active = true;
  negotiation.resolve('shared');
  assert.equal(await background, false);
  assert.equal(await fixture.BOBO.runner.ensureWorkspaceSyncedForRun(), false);
  fixture.state.serverSettings.user = '';
  assert.equal(await fixture.BOBO.runner.uploadWorkspace(), true);
  assert.equal(prepares, 0);
  assert.equal(snapshots, 1);
});

test('a sync from the previous workspace cannot swallow the new workspace sync', async () => {
  const firstSync = deferred();
  const secondSync = deferred();
  const syncCalls = [];
  const statusEvents = [];
  let statusSequence = 0;
  const fixture = loadRunner({
    state: { workspaceChangeVersion: 2, lastSyncedVersion: 1 },
    BOBO: {
      sendToServer(action) {
        if (action === 'checkFolder') return Promise.resolve({ success: true, folderPath: '/remote/workspace' });
        throw new Error('Unexpected server action: ' + action);
      },
      rclone: {
        sync(payload) {
          syncCalls.push(payload.src);
          return syncCalls.length === 1 ? firstSync.promise : secondSync.promise;
        }
      },
      workspaceSyncStatus: {
        beginSync() {
          const context = { id: ++statusSequence };
          statusEvents.push({ type: 'begin', context });
          return context;
        },
        finishSync(context, result) {
          statusEvents.push({ type: 'finish', context, result });
        }
      }
    }
  });

  const oldWorkspacePromise = fixture.BOBO.runner.manualSyncWithServer();
  await waitFor(() => syncCalls.length === 1);

  fixture.state.workspaceRoot = 'C:\\workspace-next';
  fixture.state.workspaceIdentity = 8;
  fixture.state.workspaceGeneration = 4;
  fixture.state.runIdentityEpoch = 1;
  fixture.state.workspaceChangeVersion = 1;
  fixture.state.lastSyncedVersion = -1;
  const newWorkspacePromise = fixture.BOBO.runner.syncWithServer();

  firstSync.resolve({ success: true });
  await waitFor(() => syncCalls.length === 2);
  assert.deepEqual(syncCalls, ['C:\\workspace', 'C:\\workspace-next']);

  secondSync.resolve({ success: true });
  assert.equal(await oldWorkspacePromise, false);
  assert.equal(await newWorkspacePromise, true);
  assert.deepEqual(statusEvents.map(event => event.type), ['begin', 'finish', 'begin', 'finish']);
  assert.equal(statusEvents[1].result.success, false);
  assert.equal(statusEvents[3].result.success, true);
});

test('a personal mirror failure is visible without invalidating the team sync version', async () => {
  const status = [];
  const fixture = loadRunner({
    state: { workspaceChangeVersion: 2, lastSyncedVersion: 1 },
    BOBO: {
      rclone: {
        async sync() {
          return { success: true, personalMirror: { success: false, error: { message: 'Disk quota exceeded' } } };
        }
      },
      workspaceSyncStatus: {
        beginSync() { return { id: 1 }; },
        finishSync(_context, result) { status.push(result); }
      }
    }
  });
  assert.equal(await fixture.BOBO.runner.manualSyncWithServer(), true);
  assert.equal(fixture.state.lastSyncedVersion, 2);
  assert.match(fixture.outputs.join('\n'), /Team files synced, but the personal cloud copy failed: Disk quota exceeded/);
  assert.equal(status[0].success, false);
});

test('Run on an unsupported file leaves the existing active run untouched', async () => {
  let closeCount = 0;
  const existingSocket = {
    readyState: 1,
    send() {},
    close() { closeCount += 1; }
  };
  const existingContext = {
    rootPath: 'C:\\workspace',
    workspaceIdentity: 7,
    generation: 3,
    identityEpoch: 0,
    preparation: 1,
    nonce: 9
  };
  const fixture = loadRunner({
    state: {
      tabs: [{ path: 'C:\\workspace\\notes.txt', dirty: false }],
      activeTabPath: 'C:\\workspace\\notes.txt',
      activeRunContext: existingContext,
      activeRunSocket: existingSocket,
      activeRunId: 'existing-run'
    }
  });

  fixture.BOBO.runner.runActive();
  await Promise.resolve();

  assert.equal(fixture.state.activeRunContext, existingContext);
  assert.equal(fixture.state.activeRunSocket, existingSocket);
  assert.equal(fixture.state.activeRunId, 'existing-run');
  assert.equal(closeCount, 0);
  assert.match(fixture.outputs.at(-1), /file type is not runnable/i);
});

test('workspace leave cancels a registered run before runCode responds and blocks a late WebSocket', async () => {
  const runCodeResult = deferred();
  const serverCalls = [];
  const fixture = loadRunner({
    state: {
      tabs: [{ path: 'C:\\workspace\\main.js', dirty: false }],
      activeTabPath: 'C:\\workspace\\main.js'
    },
    BOBO: {
      sendToServer(action, payload) {
        serverCalls.push({ action, payload });
        if (action === 'runCode') return runCodeResult.promise;
        if (action === 'cancelRun') return Promise.resolve({ success: true });
        throw new Error('Unexpected server action: ' + action);
      }
    }
  });

  const runPromise = fixture.BOBO.runner.runCodeOnServer('C:\\workspace\\main.js');
  await waitFor(() => serverCalls.some(call => call.action === 'runCode'));

  assert.equal(fixture.state.activeRunId, 'run-id-1');
  assert.ok(fixture.state.activeRunContext);
  assert.equal(fixture.state.activeRunSocket, null);

  await fixture.BOBO.runner.prepareWorkspaceLeave();

  const cancelCall = serverCalls.find(call => call.action === 'cancelRun');
  assert.ok(cancelCall, 'workspace leave should cancel a run whose HTTP request is pending');
  assert.equal(cancelCall.payload.runId, 'run-id-1');
  assert.equal(fixture.state.activeRunContext, null);
  assert.equal(fixture.state.activeRunSocket, null);
  assert.equal(fixture.state.activeRunId, null);
  assert.equal(fixture.state.activeRunCancelled, true);

  runCodeResult.resolve({ success: true, token: 'late-token', wsPath: '/ws' });
  await runPromise;

  assert.equal(fixture.webSocketConstructions(), 0);
  assert.equal(fixture.state.activeRunContext, null);
  assert.equal(fixture.state.activeRunId, null);
});

test('a second Run click cannot replace an in-flight preparation and Stop locks immediately', async () => {
  const runCodeResult = deferred();
  const cancelResult = deferred();
  const serverCalls = [];
  const fixture = loadRunner({
    state: {
      tabs: [{ path: 'C:\\workspace\\main.js', dirty: false }],
      activeTabPath: 'C:\\workspace\\main.js'
    },
    BOBO: {
      sendToServer(action, payload) {
        serverCalls.push({ action, payload });
        if (action === 'runCode') return runCodeResult.promise;
        if (action === 'cancelRun') return cancelResult.promise;
        throw new Error('Unexpected server action: ' + action);
      }
    }
  });

  const first = fixture.BOBO.runner.runActive();
  await waitFor(() => serverCalls.some((call) => call.action === 'runCode'));
  const second = await fixture.BOBO.runner.runActive();

  assert.equal(second, false);
  assert.equal(serverCalls.filter((call) => call.action === 'runCode').length, 1);
  assert.equal(fixture.BOBO.state.activeRunId, 'run-id-1');
  assert.match(fixture.outputs.at(-1), /already in progress/i);

  const stop = fixture.BOBO.runner.stopActiveRun();
  assert.equal(fixture.BOBO.state.activeRunId, null);
  assert.equal(fixture.BOBO.state.activeRunSocket, null);
  assert.equal(fixture.BOBO.state.activeRunCancelled, true);
  assert.equal(fixture.BOBO.state.activeRunId, null);
  assert.equal(fixture.BOBO.state.activeRunContext, null);
  assert.equal(fixture.elements['run-code'].disabled, true);
  assert.equal(fixture.elements['run-target-btn'].disabled, true);
  assert.equal(fixture.elements['run-config-btn'].disabled, true);
  cancelResult.resolve({ success: true });
  runCodeResult.resolve({ success: true, token: 'late-token', wsPath: '/ws' });
  await Promise.all([first, stop]);
  assert.equal(fixture.webSocketConstructions(), 0);
  assert.equal(fixture.elements['run-code'].disabled, false);
  assert.equal(fixture.elements['run-target-btn'].disabled, false);
  assert.equal(fixture.elements['run-config-btn'].disabled, false);
});

test('Stop invalidates a run waiting for pre-sync before it can send runCode', async () => {
  const syncResult = deferred();
  const serverCalls = [];
  let syncCalls = 0;
  const fixture = loadRunner({
    state: {
      tabs: [{ path: 'C:\\workspace\\main.js', dirty: false }],
      activeTabPath: 'C:\\workspace\\main.js',
      workspaceChangeVersion: 2,
      lastSyncedVersion: 1
    },
    BOBO: {
      sendToServer(action, payload) {
        serverCalls.push({ action, payload });
        if (action === 'checkFolder') {
          return Promise.resolve({ success: true, folderPath: '/remote/workspace' });
        }
        if (action === 'runCode') {
          return Promise.resolve({ success: true, token: 'unexpected-token', wsPath: '/ws' });
        }
        throw new Error('Unexpected server action: ' + action);
      },
      rclone: {
        sync() {
          syncCalls += 1;
          return syncResult.promise;
        }
      }
    }
  });

  const runPromise = fixture.BOBO.runner.runCodeOnServer('C:\\workspace\\main.js');
  await waitFor(() => syncCalls === 1);
  assert.equal(serverCalls.some(call => call.action === 'runCode'), false);

  await fixture.BOBO.runner.stopActiveRun();
  syncResult.resolve({ success: true });
  await runPromise;

  assert.equal(serverCalls.some(call => call.action === 'runCode'), false);
  assert.equal(fixture.webSocketConstructions(), 0);
  assert.equal(fixture.state.activeRunContext, null);
  assert.equal(fixture.state.activeRunId, null);
});

test('a stopped sync cannot finish the output session started by a later run', async () => {
  const syncResult = deferred();
  const secondRunResult = deferred();
  const serverCalls = [];
  const lifecycle = [];
  let sessionSequence = 0;
  let activeSessionId = null;
  let beginCount = 0;

  const fixture = loadRunner({
    state: {
      tabs: [{ path: 'C:\\workspace\\main.js', dirty: false }],
      activeTabPath: 'C:\\workspace\\main.js',
      workspaceChangeVersion: 2,
      lastSyncedVersion: 1
    },
    BOBO: {
      runOutput: {
        begin(payload) {
          const sessionId = ++sessionSequence;
          beginCount += 1;
          activeSessionId = sessionId;
          lifecycle.push({ type: 'begin', payload, sessionId });
          return sessionId;
        },
        isActive(sessionId) {
          return activeSessionId !== null && (sessionId === undefined || sessionId === activeSessionId);
        },
        detail(_message, options) {
          return !options || options.sessionId === undefined || options.sessionId === activeSessionId;
        },
        phase(_phase, _message, options) {
          return !options || options.sessionId === undefined || options.sessionId === activeSessionId;
        },
        finish(payload) {
          const sessionId = payload && payload.sessionId;
          const accepted = activeSessionId !== null && (sessionId === undefined || sessionId === activeSessionId);
          lifecycle.push({
            type: 'finish',
            payload,
            sessionId,
            activeSessionId,
            beginCount,
            accepted
          });
          if (accepted) activeSessionId = null;
          return accepted;
        }
      },
      rclone: { sync: () => syncResult.promise },
      sendToServer(action, payload) {
        serverCalls.push({ action, payload });
        if (action === 'checkFolder') return Promise.resolve({ success: true, folderPath: '/remote/workspace' });
        if (action === 'runCode') return secondRunResult.promise;
        if (action === 'cancelRun') return Promise.resolve({ success: true });
        throw new Error('Unexpected server action: ' + action);
      }
    }
  });

  const firstRun = fixture.BOBO.runner.runActive();
  await waitFor(() => serverCalls.some(call => call.action === 'checkFolder'));
  const firstSessionId = lifecycle.find(event => event.type === 'begin').sessionId;

  await fixture.BOBO.runner.stopActiveRun();
  const secondRun = fixture.BOBO.runner.runActive();
  await waitFor(() => lifecycle.filter(event => event.type === 'begin').length === 2);
  const secondSessionId = lifecycle.filter(event => event.type === 'begin')[1].sessionId;

  syncResult.resolve({ success: true });
  await waitFor(() => serverCalls.some(call => call.action === 'runCode'));

  const lateFirstRunFinish = lifecycle.find(event =>
    event.type === 'finish' && event.beginCount === 2 && event.payload && event.payload.cancelled === true
  );
  assert.ok(lateFirstRunFinish, 'the invalidated first run should attempt its own terminal update');
  assert.equal(lateFirstRunFinish.sessionId, firstSessionId, 'the late terminal event must retain Run A session token');
  assert.equal(lateFirstRunFinish.activeSessionId, secondSessionId);
  assert.equal(lateFirstRunFinish.accepted, false, 'Run A must not finish Run B');
  assert.equal(activeSessionId, secondSessionId, 'Run B summary must remain active');

  secondRunResult.resolve({ success: false, error: 'test cleanup' });
  assert.equal(await firstRun, false);
  assert.equal(await secondRun, false);
});

test('an identity change prevents an older sync from marking the workspace current', async () => {
  const syncResult = deferred();
  let syncCalls = 0;
  const fixture = loadRunner({
    state: {
      workspaceChangeVersion: 2,
      lastSyncedVersion: 1
    },
    BOBO: {
      sendToServer(action) {
        if (action === 'checkFolder') return Promise.resolve({ success: true, folderPath: '/remote/workspace' });
        throw new Error('Unexpected server action: ' + action);
      },
      rclone: {
        sync() {
          syncCalls += 1;
          return syncResult.promise;
        }
      }
    }
  });

  const pendingSync = fixture.BOBO.runner.manualSyncWithServer();
  await waitFor(() => syncCalls === 1);
  assert.equal(fixture.BOBO.runner.isSyncing(), true);
  assert.equal(fixture.BOBO.runner.isBusy(), false, 'sync activity must not broaden the active-run predicate');
  await fixture.BOBO.runner.invalidateRunIdentity({ skipHttp: true });
  syncResult.resolve({ success: true });

  assert.equal(await pendingSync, false);
  assert.equal(fixture.BOBO.runner.isSyncing(), false);
  assert.equal(fixture.state.lastSyncedVersion, 1);
});

test('a dirty tasks file is saved and re-resolved before the current project run syncs', async () => {
  const events = [];
  const serverCalls = [];
  const freshExecution = {
    schemaVersion: 1,
    label: 'Build current',
    kind: 'build',
    steps: [{
      id: 'task-step-1',
      label: 'Build current',
      kind: 'build',
      type: 'process',
      argv: ['npm', 'run', 'fresh-build'],
      cwd: '',
      env: {},
      dependsOn: []
    }]
  };
  let saved = false;
  const fixture = loadRunner({
    state: {
      tabs: [{ path: 'C:\\workspace\\.bobocloud\\tasks.json', dirty: true }],
      workspaceChangeVersion: 1,
      lastSyncedVersion: 1
    },
    BOBO: {
      projectTasks: {
        resolveTask(request) {
          events.push('resolve');
          assert.equal(saved, true, 'task resolution must observe the saved tasks file');
          assert.equal(request.label, 'Build current');
          assert.equal(request.context.activeFile, '');
          assert.deepEqual(Object.keys(request.context), ['activeFile']);
          assert.equal(request.inputs, undefined);
          return Promise.resolve({ success: true, execution: freshExecution });
        }
      },
      workspace: {
        saveAllTabs() {
          events.push('save');
          saved = true;
          fixture.state.tabs[0].dirty = false;
          return Promise.resolve(true);
        }
      },
      rclone: {
        sync() {
          events.push('sync');
          return Promise.resolve({ success: true });
        }
      },
      sendToServer(action, payload) {
        serverCalls.push({ action, payload });
        if (action === 'checkFolder') return Promise.resolve({ success: true, folderPath: '/remote/workspace' });
        if (action === 'runTask') return Promise.resolve({ success: false, error: 'test stop' });
        if (action === 'cancelRun') return Promise.resolve({ success: true });
        throw new Error('Unexpected server action: ' + action);
      }
    }
  });

  await fixture.BOBO.runner.runProjectTask({ label: 'Build current', context: { activeFile: '' } });

  assert.deepEqual(events.slice(0, 3), ['save', 'resolve', 'sync']);
  const runCall = serverCalls.find((call) => call.action === 'runTask');
  assert.ok(runCall);
  assert.deepEqual(runCall.payload.task.steps[0].argv, ['npm', 'run', 'fresh-build']);
});

test('an internal project task handle waits for the final server result and exposes its exit code', async () => {
  const execution = {
    schemaVersion: 1,
    label: 'Build before debug',
    kind: 'build',
    steps: [{ id: 'build', label: 'Build', kind: 'build', type: 'process', argv: ['npm', 'run', 'build'], cwd: '', env: {}, dependsOn: [] }]
  };
  const fixture = loadRunner({
    BOBO: {
      dap: { isActive: () => true },
      environmentActivity: { record: () => { throw new Error('observer failed'); } },
      sendToServer(action) {
        if (action === 'runTask') return Promise.resolve({ success: true, token: 'task-token', wsPath: '/ws' });
        if (action === 'cancelRun') return Promise.resolve({ success: true });
        throw new Error('Unexpected server action: ' + action);
      }
    }
  });

  const handle = fixture.BOBO.runner.startProjectTaskExecution(execution, { owner: 'dap-lifecycle' });
  await waitFor(() => fixture.webSockets.length === 1);
  assert.equal(handle.getState().state, 'running');
  fixture.webSockets[0].readyState = 1;
  fixture.webSockets[0].onopen();
  fixture.webSockets[0].onmessage({ data: JSON.stringify({ type: 'result', success: false, returncode: 7 }) });

  assert.deepEqual(JSON.parse(JSON.stringify(await handle.completion)), {
    success: false,
    returnCode: 7,
    cancelled: false,
    code: 'task-failed',
    message: '',
    runId: 'run-id-1',
    label: 'Build before debug'
  });
  assert.equal(handle.getState().state, 'failed');
  assert.equal(fixture.BOBO.runner.isBusy(), false);
});

test('a completed stream produces one structured result and normal close stays silent', async () => {
  const lifecycle = [];
  let active = false;
  const execution = {
    schemaVersion: 1,
    label: 'Compact output',
    kind: 'build',
    steps: [{ id: 'build', label: 'Build', kind: 'build', type: 'process', argv: ['node', 'build.js'], cwd: '', env: {}, dependsOn: [] }]
  };
  const fixture = loadRunner({
    BOBO: {
      runOutput: {
        begin(payload) { active = true; lifecycle.push({ type: 'begin', payload }); },
        isActive() { return active; },
        detail(message) { lifecycle.push({ type: 'detail', message }); },
        phase(phase, message) { lifecycle.push({ type: 'phase', phase, message }); },
        handleStatus(payload) { lifecycle.push({ type: 'status', payload }); },
        finish(payload) { lifecycle.push({ type: 'finish', payload }); }
      },
      dap: { isActive: () => true },
      sendToServer(action) {
        if (action === 'runTask') return Promise.resolve({ success: true, token: 'task-token', wsPath: '/ws' });
        if (action === 'cancelRun') return Promise.resolve({ success: true });
        throw new Error('Unexpected server action: ' + action);
      }
    }
  });

  const handle = fixture.BOBO.runner.startProjectTaskExecution(execution, { owner: 'dap-lifecycle' });
  await waitFor(() => fixture.webSockets.length === 1);
  const socket = fixture.webSockets[0];
  socket.readyState = 1;
  socket.onopen();
  socket.onmessage({ data: JSON.stringify({ type: 'status', stage: 'docker', message: '[docker] Container reused' }) });
  socket.onmessage({ data: JSON.stringify({ type: 'stdout', stage: 'run:node', line: 'user output' }) });
  await socket.onmessage({ data: JSON.stringify({ type: 'result', success: true, returncode: 0 }) });
  socket.onclose();
  await handle.completion;

  const finishes = lifecycle.filter(event => event.type === 'finish');
  assert.equal(finishes.length, 1);
  assert.equal(finishes[0].payload.success, true);
  assert.equal(finishes[0].payload.returnCode, 0);
  assert.equal(lifecycle.filter(event => event.type === 'status').length, 1);
  assert.ok(fixture.outputs.includes('user output'));
  assert.equal(fixture.outputs.includes('WebSocket stream connected'), false);
  assert.equal(fixture.outputs.includes('WebSocket stream closed'), false);
  assert.equal(fixture.outputs.some(line => /^Return code:/.test(line)), false);
});

test('stream fragments reach rendering immediately but problem matching receives complete lines', async () => {
  const consumed = [];
  let matcherFinished = 0;
  const execution = {
    schemaVersion: 1,
    label: 'Fragmented diagnostics',
    kind: 'build',
    problemMatcher: '$gcc',
    steps: [{ id: 'build', label: 'Build', kind: 'build', type: 'process', argv: ['gcc', 'main.c'], cwd: '', env: {}, dependsOn: [] }]
  };
  const fixture = loadRunner({
    BOBO: {
      taskProblemMatcher: {
        begin() {
          return {
            consume(line, stage) { consumed.push({ line: String(line), stage: String(stage || '') }); },
            finish() { matcherFinished += 1; }
          };
        }
      },
      sendToServer(action) {
        if (action === 'runTask') return Promise.resolve({ success: true, token: 'task-token', wsPath: '/ws' });
        if (action === 'cancelRun') return Promise.resolve({ success: true });
        throw new Error('Unexpected server action: ' + action);
      }
    }
  });

  const handle = fixture.BOBO.runner.startProjectTaskExecution(execution, { owner: 'fragment-test' });
  await waitFor(() => fixture.webSockets.length === 1);
  const socket = fixture.webSockets[0];
  socket.readyState = 1;
  socket.onopen();
  socket.onmessage({ data: JSON.stringify({
    type: 'stderr', stage: 'task:build', line: 'main.c:10:', fragment: true,
    append: false, replace: false, newline: false
  }) });
  assert.equal(consumed.length, 0, 'partial diagnostics must not reach the matcher');
  socket.onmessage({ data: JSON.stringify({
    type: 'stderr', stage: 'task:build', line: '5: error: broken', fragment: true,
    append: true, replace: false, newline: true
  }) });
  socket.onmessage({ data: JSON.stringify({
    type: 'stdout', stage: 'task:build', line: 'unterminated tail', fragment: true,
    append: false, replace: false, newline: false
  }) });
  await socket.onmessage({ data: JSON.stringify({ type: 'result', success: false, returncode: 1 }) });
  await handle.completion;

  assert.deepEqual(consumed, [
    { line: 'main.c:10:5: error: broken', stage: 'task:build' },
    { line: 'unterminated tail', stage: 'task:build' }
  ]);
  assert.ok(matcherFinished >= 1);
  const fragmentCalls = fixture.outputCalls.filter(call => call.options && call.options.streamFragment === true);
  assert.equal(fragmentCalls.length, 3);
  assert.equal(fragmentCalls[1].options.append, true);
  assert.equal(fragmentCalls[1].options.newline, true);
});

test('a run result waits for artifact persistence and reports save failures before finishing', async () => {
  const artifactWrite = deferred();
  const finishes = [];
  const execution = {
    schemaVersion: 1,
    label: 'Artifact build',
    kind: 'build',
    steps: [{ id: 'build', label: 'Build', kind: 'build', type: 'process', argv: ['node', 'build.js'], cwd: '', env: {}, dependsOn: [] }]
  };
  const fixture = loadRunner({
    api: {
      saveArtifact() { return artifactWrite.promise; }
    },
    BOBO: {
      runOutput: {
        begin() { return 1; },
        isActive() { return true; },
        detail() { return true; },
        phase() { return true; },
        handleStatus() { return true; },
        finish(payload) { finishes.push(payload); return true; }
      },
      dap: { isActive: () => true },
      sendToServer(action) {
        if (action === 'runTask') return Promise.resolve({ success: true, token: 'task-token', wsPath: '/ws' });
        if (action === 'cancelRun') return Promise.resolve({ success: true });
        throw new Error('Unexpected server action: ' + action);
      }
    }
  });

  const handle = fixture.BOBO.runner.startProjectTaskExecution(execution, { owner: 'dap-lifecycle' });
  await waitFor(() => fixture.webSockets.length === 1);
  const socket = fixture.webSockets[0];
  socket.readyState = 1;
  socket.onopen();
  await socket.onmessage({ data: JSON.stringify({
    type: 'artifact', path: 'dist/output.js', fileType: 'text', chunkCount: 1, chunkIndex: 0, data: 'output'
  }) });
  const artifactsComplete = socket.onmessage({ data: JSON.stringify({ type: 'artifactsComplete' }) });
  const result = socket.onmessage({ data: JSON.stringify({ type: 'result', success: true, returncode: 0 }) });
  await Promise.resolve();

  assert.equal(finishes.length, 0, 'the success summary must wait until artifact persistence finishes');
  assert.equal(handle.getState().state, 'running');

  artifactWrite.reject(new Error('disk full'));
  await Promise.all([artifactsComplete, result]);
  const outcome = await handle.completion;
  assert.equal(outcome.success, false);
  assert.equal(outcome.code, 'artifact-save-failed');
  assert.match(outcome.message, /1 artifact/);
  assert.equal(finishes.length, 1);
  assert.equal(finishes[0].success, false);
  assert.equal(finishes[0].returnCode, 0);
  assert.match(finishes[0].message, /1 artifact/);
  assert.equal(fixture.BOBO.runner.isBusy(), false);
});

test('a project task stream error fails its summary and settles its handle', async () => {
  const lifecycle = [];
  let activeSessionId = null;
  let sessionSequence = 0;
  const execution = {
    schemaVersion: 1,
    label: 'Failing build',
    kind: 'build',
    steps: [{ id: 'build', label: 'Build', kind: 'build', type: 'process', argv: ['node', 'build.js'], cwd: '', env: {}, dependsOn: [] }]
  };
  const fixture = loadRunner({
    BOBO: {
      runOutput: {
        begin(payload) {
          activeSessionId = ++sessionSequence;
          lifecycle.push({ type: 'begin', payload, sessionId: activeSessionId });
          return activeSessionId;
        },
        isActive(sessionId) {
          return activeSessionId !== null && (sessionId === undefined || sessionId === activeSessionId);
        },
        detail() {},
        phase() {},
        handleStatus() {},
        finish(payload) {
          const accepted = activeSessionId !== null &&
            (payload.sessionId === undefined || payload.sessionId === activeSessionId);
          lifecycle.push({ type: 'finish', payload, accepted });
          if (accepted) activeSessionId = null;
          return accepted;
        }
      },
      dap: { isActive: () => true },
      sendToServer(action) {
        if (action === 'runTask') return Promise.resolve({ success: true, token: 'task-token', wsPath: '/ws' });
        if (action === 'cancelRun') return Promise.resolve({ success: true });
        throw new Error('Unexpected server action: ' + action);
      }
    }
  });

  const handle = fixture.BOBO.runner.startProjectTaskExecution(execution, { owner: 'dap-lifecycle' });
  await waitFor(() => fixture.webSockets.length === 1);
  const socket = fixture.webSockets[0];
  socket.readyState = 1;
  socket.onopen();
  await socket.onmessage({ data: JSON.stringify({
    type: 'error',
    code: 'runtime-failed',
    message: 'Container startup failed'
  }) });

  const outcome = await handle.completion;
  assert.equal(outcome.success, false);
  assert.equal(outcome.code, 'runtime-failed');
  assert.equal(outcome.message, 'Container startup failed');
  assert.equal(handle.getState().state, 'failed');
  assert.equal(fixture.BOBO.runner.isBusy(), false);

  const finishes = lifecycle.filter(event => event.type === 'finish');
  assert.equal(finishes.length, 1, 'the task error should produce one terminal summary update');
  assert.equal(finishes[0].accepted, true);
  assert.equal(finishes[0].payload.success, false);
  assert.equal(finishes[0].payload.message, 'Container startup failed');
  assert.equal(finishes[0].payload.sessionId, lifecycle[0].sessionId);
});

test('a normal file run closes its completed stream without adding transport noise', async () => {
  const finishes = [];
  let active = false;
  const filePath = 'C:\\workspace\\main.js';
  const fixture = loadRunner({
    state: {
      tabs: [{ path: filePath, dirty: false }],
      activeTabPath: filePath
    },
    BOBO: {
      runOutput: {
        begin() { active = true; },
        isActive() { return active; },
        detail() {},
        phase() {},
        handleStatus() {},
        finish(payload) { finishes.push(payload); }
      },
      sendToServer(action) {
        if (action === 'runCode') return Promise.resolve({ success: true, token: 'run-token', wsPath: '/ws' });
        if (action === 'cancelRun') return Promise.resolve({ success: true });
        throw new Error('Unexpected server action: ' + action);
      }
    }
  });

  const runPromise = fixture.BOBO.runner.runActive();
  await waitFor(() => fixture.webSockets.length === 1);
  const socket = fixture.webSockets[0];
  socket.readyState = 1;
  socket.onopen();
  assert.equal(await runPromise, true);
  await socket.onmessage({ data: JSON.stringify({ type: 'result', success: true, returncode: 0 }) });
  socket.onclose();
  await Promise.resolve();

  assert.equal(finishes.length, 1);
  assert.equal(finishes[0].success, true);
  assert.equal(fixture.outputs.includes('WebSocket stream closed'), false);
  assert.equal(fixture.outputs.some(line => /^Return code:/.test(line)), false);
  assert.equal(fixture.BOBO.runner.isBusy(), false);
});

test('a project task stream close settles even when problem cleanup throws', async () => {
  const execution = {
    schemaVersion: 1,
    label: 'Interrupted build',
    kind: 'build',
    problemMatcher: ['$test'],
    steps: [{ id: 'build', label: 'Build', kind: 'build', type: 'process', argv: ['build'], cwd: '', env: {}, dependsOn: [] }]
  };
  const fixture = loadRunner({
    BOBO: {
      dap: { isActive: () => true },
      taskProblemMatcher: {
        begin: () => ({ consume() {}, finish() { throw new Error('matcher cleanup failed'); } })
      },
      sendToServer(action) {
        if (action === 'runTask') return Promise.resolve({ success: true, token: 'task-token', wsPath: '/ws' });
        if (action === 'cancelRun') return Promise.resolve({ success: true });
        throw new Error('Unexpected server action: ' + action);
      }
    }
  });

  const handle = fixture.BOBO.runner.startProjectTaskExecution(execution, { owner: 'dap-lifecycle' });
  await waitFor(() => fixture.webSockets.length === 1);
  fixture.webSockets[0].readyState = 1;
  fixture.webSockets[0].onopen();
  fixture.webSockets[0].onclose();

  const outcome = await handle.completion;
  assert.equal(outcome.success, false);
  assert.equal(outcome.code, 'stream-closed');
  assert.equal(fixture.BOBO.runner.isBusy(), false);
});

test('cancelling an internal project task during sync prevents runTask from being sent', async () => {
  const syncResult = deferred();
  const serverCalls = [];
  const execution = {
    schemaVersion: 1,
    label: 'Cancelled build',
    kind: 'build',
    steps: [{ id: 'build', label: 'Build', kind: 'build', type: 'process', argv: ['npm', 'run', 'build'], cwd: '', env: {}, dependsOn: [] }]
  };
  const fixture = loadRunner({
    state: { workspaceChangeVersion: 2, lastSyncedVersion: 1 },
    BOBO: {
      dap: { isActive: () => true },
      rclone: { sync: () => syncResult.promise },
      sendToServer(action, payload) {
        serverCalls.push({ action, payload });
        if (action === 'checkFolder') return Promise.resolve({ success: true, folderPath: '/remote/workspace' });
        if (action === 'cancelRun') return Promise.resolve({ success: true });
        if (action === 'runTask') return Promise.resolve({ success: true, token: 'unexpected', wsPath: '/ws' });
        throw new Error('Unexpected server action: ' + action);
      }
    }
  });

  const handle = fixture.BOBO.runner.startProjectTaskExecution(execution, { owner: 'dap-lifecycle' });
  await waitFor(() => serverCalls.some((call) => call.action === 'checkFolder'));
  assert.equal(await handle.cancel('debug-cancelled'), true);
  const outcome = await handle.completion;
  assert.equal(outcome.cancelled, true);
  assert.equal(outcome.code, 'debug-cancelled');
  syncResult.resolve({ success: true });
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(serverCalls.some((call) => call.action === 'runTask'), false);
  assert.equal(fixture.webSocketConstructions(), 0);
});

test('identity invalidation marks an internal task handle as cancelled', async () => {
  const syncResult = deferred();
  const serverCalls = [];
  const fixture = loadRunner({
    state: { workspaceChangeVersion: 2, lastSyncedVersion: 1 },
    BOBO: {
      dap: { isActive: () => true },
      rclone: { sync: () => syncResult.promise },
      sendToServer(action, payload) {
        serverCalls.push({ action, payload });
        if (action === 'checkFolder') return Promise.resolve({ success: true, folderPath: '/remote/workspace' });
        if (action === 'cancelRun') return Promise.resolve({ success: true });
        throw new Error('Unexpected server action: ' + action);
      }
    }
  });
  const handle = fixture.BOBO.runner.startProjectTaskExecution({
    schemaVersion: 1,
    label: 'Invalidated build',
    kind: 'build',
    steps: [{ id: 'build', label: 'Build', kind: 'build', type: 'process', argv: ['build'], cwd: '', env: {}, dependsOn: [] }]
  }, { owner: 'dap-lifecycle' });

  await waitFor(() => serverCalls.some((call) => call.action === 'checkFolder'));
  await fixture.BOBO.runner.invalidateRunIdentity({ skipHttp: true });
  const outcome = await handle.completion;
  assert.equal(outcome.cancelled, true);
  assert.equal(outcome.code, 'identity-change');
  assert.deepEqual(JSON.parse(JSON.stringify(handle.getState())), { state: 'cancelled', runId: '', cancelled: true });
  syncResult.resolve({ success: true });
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(serverCalls.some((call) => call.action === 'runTask'), false);
});

test('negotiated run and task gates stop requests before server transport', async () => {
  const serverCalls = [];
  const fixture = loadRunner({
    state: {
      tabs: [{ path: 'C:\\workspace\\main.js', dirty: false }],
      activeTabPath: 'C:\\workspace\\main.js'
    },
    BOBO: {
      cloudFeaturePolicy: { evaluate: feature => ({ available: false, state: 'compatible', reason: 'feature_disabled', feature }) },
      sendToServer(action, payload) {
        serverCalls.push({ action, payload });
        return Promise.resolve({ success: true });
      }
    }
  });

  assert.equal(await fixture.BOBO.runner.runActive(), false);
  const handle = fixture.BOBO.runner.startProjectTaskExecution({
    schemaVersion: 1,
    label: 'Blocked task',
    kind: 'build',
    steps: [{ id: 'build', label: 'Build', kind: 'build', type: 'process', argv: ['build'], cwd: '', env: {}, dependsOn: [] }]
  }, { owner: 'dap-lifecycle' });
  const outcome = await handle.completion;
  assert.equal(outcome.success, false);
  assert.equal(outcome.code, 'feature-disabled');
  assert.equal(serverCalls.length, 0);
  assert.equal(fixture.webSocketConstructions(), 0);
});

test('cancelling an interactive task input settles preparation without syncing or starting a server run', async () => {
  const serverCalls = [];
  let resolveCalls = 0;
  const fixture = loadRunner({
    BOBO: {
      projectTasks: {
        resolveTask(request) {
          resolveCalls += 1;
          assert.equal(request.label, 'Interactive');
          assert.deepEqual(Object.keys(request.context), []);
          assert.equal(request.inputs, undefined);
          return Promise.resolve({
            success: false,
            inputRequired: true,
            inputRequests: [{ id: 'name', type: 'promptString', description: 'Name', default: '', password: false, options: [] }]
          });
        },
        resolveInputRequests: () => Promise.resolve(null)
      },
      rclone: { sync: () => { throw new Error('sync must not start before task inputs are accepted'); } },
      sendToServer(action, payload) {
        serverCalls.push({ action, payload });
        return Promise.resolve({ success: true });
      }
    }
  });

  assert.equal(await fixture.BOBO.runner.runProjectTask({ label: 'Interactive', context: {} }), false);
  assert.equal(resolveCalls, 1);
  assert.deepEqual(serverCalls, []);
  assert.equal(fixture.webSocketConstructions(), 0);
  assert.match(fixture.outputs.at(-1), /cancelled/i);
});

test('accepted task inputs are resolved before synchronization and the server receives only the final plan', async () => {
  const events = [];
  const execution = {
    schemaVersion: 1,
    label: 'Interactive',
    kind: 'custom',
    presentation: { reveal: 'never', echo: false, focus: false, clear: false },
    runOptions: { reevaluateOnRerun: true, runOn: 'default' },
    steps: [{ id: 'step', label: 'Interactive', kind: 'custom', type: 'process', argv: ['echo', 'accepted'], cwd: '', env: {}, dependsOn: [], echo: false, displayCommand: 'echo accepted' }]
  };
  let resolveCalls = 0;
  const fixture = loadRunner({
    BOBO: {
      projectTasks: {
        resolveTask(request) {
          resolveCalls += 1;
          events.push(resolveCalls === 1 ? 'resolve:inputs' : 'resolve:plan');
          assert.equal(request.label, 'Interactive');
          assert.deepEqual(Object.keys(request.context), []);
          if (resolveCalls === 1) {
            assert.equal(request.inputs, undefined);
            return Promise.resolve({ success: false, inputRequired: true, inputRequests: [{ id: 'name', type: 'promptString' }] });
          }
          assert.equal(request.inputs.name, 'accepted');
          assert.deepEqual(Object.keys(request.inputs), ['name']);
          return Promise.resolve({ success: true, execution });
        },
        resolveInputRequests() { events.push('input'); return Promise.resolve({ name: 'accepted' }); }
      },
      sendToServer(action, payload) {
        if (action === 'runTask') {
          events.push('runTask');
          assert.deepEqual(payload.task.steps[0].argv, ['echo', 'accepted']);
          return Promise.resolve({ success: false, error: 'test stop' });
        }
        if (action === 'cancelRun') return Promise.resolve({ success: true });
        throw new Error('Unexpected server action: ' + action);
      }
    }
  });

  await fixture.BOBO.runner.runProjectTask({ label: 'Interactive', context: {} });
  assert.deepEqual(events, ['resolve:inputs', 'input', 'resolve:plan', 'runTask']);
});

test('task presentation is applied locally and UI metadata never crosses the server boundary', async () => {
  const serverCalls = [];
  const panels = [];
  let clearCount = 0;
  const fixture = loadRunner({
    BOBO: {
      clearRunOutput() { clearCount += 1; },
      switchToPanel(panel) { panels.push(panel); },
      sendToServer(action, payload) {
        serverCalls.push({ action, payload });
        if (action === 'runTask') return Promise.resolve({ success: false, error: 'test stop' });
        if (action === 'cancelRun') return Promise.resolve({ success: true });
        throw new Error('Unexpected server action: ' + action);
      }
    }
  });
  const execution = {
    schemaVersion: 1,
    label: 'Presented',
    kind: 'build',
    source: 'vscode',
    presentation: { reveal: 'always', echo: true, focus: true, clear: true },
    runOptions: { reevaluateOnRerun: false, runOn: 'default' },
    problemMatcher: '$test',
    steps: [{
      id: 'build', label: 'Build', kind: 'build', type: 'process', argv: ['node', 'build.js'], cwd: '', env: {}, dependsOn: [],
      echo: true, displayCommand: 'node build.js'
    }]
  };

  assert.equal(await fixture.BOBO.runner.runProjectTask(execution), false);
  assert.equal(clearCount, 1);
  assert.deepEqual(panels, ['output']);
  assert.equal(fixture.focusedElement(), 'panel-output');
  assert.ok(fixture.outputs.includes('$ node build.js'));
  const runCall = serverCalls.find((call) => call.action === 'runTask');
  assert.ok(runCall);
  assert.deepEqual(Object.keys(runCall.payload.task).sort(), ['kind', 'label', 'schemaVersion', 'source', 'steps']);
  assert.deepEqual(Object.keys(runCall.payload.task.steps[0]).sort(), ['argv', 'cwd', 'dependsOn', 'env', 'id', 'kind', 'label', 'type']);
  assert.equal(runCall.payload.task.source, 'vscode');
  assert.equal(runCall.payload.task.presentation, undefined);
  assert.equal(runCall.payload.task.runOptions, undefined);
  assert.equal(runCall.payload.task.problemMatcher, undefined);
  assert.equal(runCall.payload.task.steps[0].displayCommand, undefined);
  assert.equal(runCall.payload.task.steps[0].echo, undefined);
  assert.deepEqual(runCall.payload.task.steps[0].argv, ['node', 'build.js']);

  const silentWithMatcher = Object.assign({}, execution, {
    presentation: { reveal: 'silent', echo: false, focus: false, clear: false }
  });
  await fixture.BOBO.runner.runProjectTask(silentWithMatcher);
  assert.deepEqual(panels, ['output', 'output'], 'user-launched tasks reveal their output even with a matcher');
  const silentWithoutMatcher = Object.assign({}, silentWithMatcher);
  delete silentWithoutMatcher.problemMatcher;
  await fixture.BOBO.runner.runProjectTask(silentWithoutMatcher);
  assert.equal(panels.length, 3);
  await fixture.BOBO.runner.runProjectTask(Object.assign({}, silentWithoutMatcher, {
    presentation: { reveal: 'never', echo: false, focus: false, clear: false }
  }));
  assert.deepEqual(panels, Array(4).fill('output'));
});

test('reevaluateOnRerun false reuses the resolved plan inside the same workspace identity', async () => {
  const runPayloads = [];
  let resolveCalls = 0;
  const execution = {
    schemaVersion: 1,
    label: 'Stable rerun',
    kind: 'test',
    presentation: { reveal: 'never', echo: false, focus: false, clear: false },
    runOptions: { reevaluateOnRerun: false, runOn: 'default' },
    steps: [{ id: 'test', label: 'Test', kind: 'test', type: 'process', argv: ['test', 'first-value'], cwd: '', env: {}, dependsOn: [], echo: false, displayCommand: 'test first-value' }]
  };
  const fixture = loadRunner({
    BOBO: {
      projectTasks: {
        resolveTask() {
          resolveCalls += 1;
          return Promise.resolve({ success: true, execution });
        }
      },
      sendToServer(action, payload) {
        if (action === 'runTask') {
          runPayloads.push(payload.task);
          return Promise.resolve({ success: false, error: 'test stop' });
        }
        if (action === 'cancelRun') return Promise.resolve({ success: true });
        throw new Error('Unexpected server action: ' + action);
      }
    }
  });

  assert.equal(fixture.BOBO.runner.canRerunLastProjectTask(), false);
  await fixture.BOBO.runner.runProjectTask({ label: 'Stable rerun', context: { activeFile: 'first.js' } });
  assert.equal(fixture.BOBO.runner.canRerunLastProjectTask(), true);
  await fixture.BOBO.runner.rerunLastProjectTask({ activeFile: 'second.js' });
  assert.equal(resolveCalls, 1);
  assert.equal(runPayloads.length, 2);
  assert.deepEqual(runPayloads.map((task) => task.steps[0].argv), [
    ['test', 'first-value'],
    ['test', 'first-value']
  ]);

  fixture.state.workspaceIdentity = 8;
  assert.equal(fixture.BOBO.runner.canRerunLastProjectTask(), false);
  assert.equal(fixture.BOBO.runner.rerunLastProjectTask({ activeFile: 'third.js' }), false);
  assert.match(fixture.outputs.at(-1), /no project task/i);
});

test('reevaluateOnRerun true resolves again with the current editor context', async () => {
  const resolvedContexts = [];
  const runArguments = [];
  const fixture = loadRunner({
    BOBO: {
      projectTasks: {
        resolveTask(request) {
          const activeFile = String(request.context.activeFile || '');
          resolvedContexts.push(activeFile);
          return Promise.resolve({
            success: true,
            execution: {
              schemaVersion: 1,
              label: 'Dynamic rerun',
              kind: 'test',
              presentation: { reveal: 'never', echo: false, focus: false, clear: false },
              runOptions: { reevaluateOnRerun: true, runOn: 'default' },
              steps: [{ id: 'test', label: 'Test', kind: 'test', type: 'process', argv: ['test', activeFile], cwd: '', env: {}, dependsOn: [], echo: false, displayCommand: 'test' }]
            }
          });
        }
      },
      sendToServer(action, payload) {
        if (action === 'runTask') {
          runArguments.push(payload.task.steps[0].argv.slice());
          return Promise.resolve({ success: false, error: 'test stop' });
        }
        if (action === 'cancelRun') return Promise.resolve({ success: true });
        throw new Error('Unexpected server action: ' + action);
      }
    }
  });

  await fixture.BOBO.runner.runProjectTask({ label: 'Dynamic rerun', context: { activeFile: 'first.js' } });
  await fixture.BOBO.runner.rerunLastProjectTask({ activeFile: 'second.js' });
  assert.deepEqual(resolvedContexts, ['first.js', 'second.js']);
  assert.deepEqual(runArguments, [['test', 'first.js'], ['test', 'second.js']]);
});

test('only input demand opens stdin and a slow tree refresh cannot hold the final result', async () => {
  const finishes = [];
  const tree = deferred();
  let refreshing = false;
  const fixture = loadRunner({
    api: {readTree() { refreshing = true; return tree.promise; }},
    BOBO: {
      sendToServer: async () => ({success: true, token: 'token'}),
      runOutput: {begin() {return 1;}, finish(result) {finishes.push(result);}}
    }
  });
  const started = fixture.BOBO.runner.runCodeOnServer('C:\\workspace\\example.js');
  await waitFor(() => fixture.webSockets.length === 1);
  const socket = fixture.webSockets[0];
  const sent = [];
  socket.send = value => sent.push(JSON.parse(value));
  socket.readyState = 1;
  socket.onopen();
  await started;
  const frame = payload => socket.onmessage({data: JSON.stringify(payload)});
  const row = fixture.elements['stdin-input-row'];
  const input = fixture.elements['stdin-input'];
  await frame({type: 'status', stage:'run:node', message:'node example.js'});
  await frame({type: 'stdout', line:'Hello'});
  assert.equal(row.style.display, 'none');
  assert.equal(fixture.elements['stdin-manual'].disabled, false);
  await frame({type:'inputWait', waitId:1, waiting:true, timeoutMs:40000});
  assert.equal(row.style.display,'');
  assert.match(fixture.elements['stdin-countdown'].textContent,/40/);
  input.value = '42';
  input.onkeydown({key:'Enter', preventDefault() {}});
  assert.equal(sent.at(-1).data, '42\n');
  assert.equal(sent.at(-1).waitId, 1);
  await frame({type:'inputWait', waitId:2, waiting:true, timeoutMs:40000});
  await frame({type:'inputWait', waitId:1, waiting:false});
  assert.equal(row.style.display,'');
  await frame({type:'artifact',path:'a.txt',fileType:'text',chunkIndex:0,chunkCount:1,data:'hello'});
  await frame({type:'artifactsComplete'});
  assert.equal(refreshing,true);
  await frame({type:'stderr',stage:'run:node',line:'ReferenceError: missingValue is not defined'});
  await frame({type:'result',success:false,returncode:1});
  assert.match(finishes.at(-1).message,/ReferenceError/);
  assert.equal(fixture.state.activeRunId,null);
  assert.equal(row.style.display,'none');
  tree.resolve(null);
});
