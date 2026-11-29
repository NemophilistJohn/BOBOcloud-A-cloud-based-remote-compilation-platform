'use strict';

const { test, expect, _electron: electron } = require('@playwright/test');
const https = require('node:https');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { privateTLS } = require('./helpers/private-tls.cjs');

test('Electron HTTPS accepts renewed certificates under the original root, including existing non-CA identities', async () => {
  test.setTimeout(60000);
  const profile = fs.mkdtempSync(path.join(os.tmpdir(), 'bobo-tls-profile-'));
  const app = await electron.launch({ args: ['.', '--user-data-dir=' + path.join(profile, 'chromium')],
    env: { ...process.env, APPDATA: path.join(profile, 'appdata'), HOME: path.join(profile, 'home'),
      USERPROFILE: path.join(profile, 'home'), XDG_CONFIG_HOME: path.join(profile, 'xdg'), ELECTRON_DISABLE_SECURITY_WARNINGS: 'true' } });
  const cases = [];
  try {
    await app.firstWindow();
    for (const legacy of [false, true]) {
      const fixture = privateTLS({ legacy });
      const first = fixture.leaf(); const renewed = fixture.leaf('renewed');
      const wrongHost = fixture.leaf('wrong', 'different.test');
      const wrongRoot = privateTLS();
      const server = https.createServer(first, (_req, res) => { res.setHeader('Connection', 'close'); res.end('secure'); });
      cases.push({ fixture, wrongRoot, server });
      await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
      const request = () => app.evaluate(async ({ app: electronApp, session }, info) => {
        const requireMain = process.getBuiltinModule('module').createRequire(electronApp.getAppPath() + '/package.json');
        const { createSecureTransportGuard } = requireMain('./main/secure-transport');
        const partition = session.fromPartition('tls-renewal-' + Math.random());
        const guard = createSecureTransportGuard();
        guard.update({ ip: '127.0.0.1', secureTransport: true, certificateFingerprints: [info.pin] });
        partition.setCertificateVerifyProc((req, callback) => callback(guard.verify(req)));
        try {
          const response = await partition.fetch(info.url, { credentials: 'omit', redirect: 'error', signal: AbortSignal.timeout(5000) });
          return await response.text();
        } catch (_) { return 'rejected'; }
        finally { partition.setCertificateVerifyProc(null); await partition.closeAllConnections(); }
      }, { pin: fixture.pin, url: 'https://127.0.0.1:' + server.address().port });
      expect(await request()).toBe('secure');
      server.setSecureContext(renewed);
      expect(await request()).toBe('secure');
      server.setSecureContext(wrongHost);
      expect(await request()).toBe('rejected');
      server.setSecureContext(wrongRoot.leaf());
      expect(await request()).toBe('rejected');
      server.setSecureContext(renewed);
      expect(await request()).toBe('secure');
    }
  } finally {
    await app.close();
    for (const { fixture, wrongRoot, server } of cases) {
      await new Promise(resolve => server.close(resolve)); fixture.close(); wrongRoot.close();
    }
    fs.rmSync(profile, { recursive: true, force: true });
  }
});
