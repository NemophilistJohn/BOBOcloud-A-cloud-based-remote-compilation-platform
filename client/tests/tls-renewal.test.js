'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const https = require('node:https');
const { WebSocketServer } = require('ws');
const { privateTLS } = require('./helpers/private-tls.cjs');
const { verifyPinnedCertificate } = require('../main/certificate-chain');
const { createSecureTransportGuard } = require('../main/secure-transport');
const { createCloudWebSocketFactory, createCloudPeerVerifier } = require('../main/cloud-websocket');

test('one original root accepts renewed certificates after years offline, rejecting wrong identities, hosts and validity', t => {
  const f = privateTLS(); t.after(f.close);
  const first = f.leaf();
  const later = f.leaf('future', '127.0.0.1', 365*5);
  const guard = createSecureTransportGuard(); guard.update({ ip: '127.0.0.1', secureTransport: true, certificateFingerprints: [f.pin] });
  assert.equal(guard.verify({ hostname: '127.0.0.1', certificate: first.electron }), 0);
  assert.equal(guard.verify({ hostname: '127.0.0.1', certificate: {
    data: first.node.raw.toString('binary'), issuerCert: { data: f.root.raw.toString('binary') }
  } }), 0);
  assert.equal(verifyPinnedCertificate(later.node, [f.pin], '127.0.0.1', Date.now()+365*4*86400000), true);
  assert.throws(() => verifyPinnedCertificate(first.node, [f.pin], '127.0.0.1', Date.now()+91*86400000), { code: 'certificate_expired' });
  assert.throws(() => verifyPinnedCertificate(first.node, [f.pin], '127.0.0.1', Date.now()-86400000), { code: 'certificate_not_yet_valid' });
  assert.throws(() => verifyPinnedCertificate(first.node, ['00'.repeat(32)], '127.0.0.1'), { code: 'certificate_mismatch' });
  assert.throws(() => verifyPinnedCertificate(first.node, [f.pin], 'wrong.test'), { code: 'certificate_mismatch' });
  assert.equal(guard.verify({ hostname: 'different.test', certificate: first.electron }), -3);
  const other = privateTLS(); t.after(other.close);
  assert.throws(() => verifyPinnedCertificate({ ...first.node, issuerCertificate: { raw: other.root.raw } }, [other.pin], '127.0.0.1'), { code: 'certificate_mismatch' });
  assert.throws(() => verifyPinnedCertificate({ fingerprint256: f.pin }, [f.pin], '127.0.0.1'), { code: 'certificate_mismatch' });
  assert.throws(() => verifyPinnedCertificate(first.node, [f.pin], '127.0.0.1', Date.parse(f.root.validTo)+1000), { code: 'certificate_expired' });
});

test('original legacy non-CA certificate remains the pinned identity and may sign a direct server leaf', t => {
  const f = privateTLS({ legacy: true }); t.after(f.close);
  const leaf = f.leaf();
  assert.equal(f.root.ca, false);
  assert.equal(verifyPinnedCertificate(leaf.node, [f.pin], '127.0.0.1'), true);
  assert.equal(verifyPinnedCertificate({ raw: leaf.node.raw }, [f.pin], '127.0.0.1'), true);
  assert.throws(() => verifyPinnedCertificate({ raw: leaf.node.raw.subarray(0, -1) }, [f.pin], '127.0.0.1'), { code: 'certificate_mismatch' });
  const tampered = Buffer.from(leaf.node.raw);
  tampered[tampered.length - 1] ^= 1;
  assert.throws(() => verifyPinnedCertificate({ raw: tampered }, [f.pin], '127.0.0.1'), { code: 'certificate_mismatch' });
  assert.equal(verifyPinnedCertificate({ raw: f.root.raw }, [f.pin], '127.0.0.1'), true);
});

test('real WSS handshakes keep original trust across hot rotation, including legacy identity chains', async t => {
  for (const legacy of [false, true]) {
    const f = privateTLS({ legacy }); t.after(f.close);
    const first = f.leaf(); const next = f.leaf('next');
    const server = https.createServer(first);
    const wss = new WebSocketServer({ server });
    await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
    t.after(async () => { wss.close(); await new Promise(resolve => server.close(resolve)); });
    const settings = { certificateFingerprints: [f.pin] };
    const connect = () => new Promise((resolve, reject) => {
      const url = 'wss://127.0.0.1:' + server.address().port;
      const socket = createCloudWebSocketFactory(settings)(url);
      socket.once('error', reject);
      socket.once('open', () => {
        try { createCloudPeerVerifier(settings)(socket, url); socket.close(); resolve(); }
        catch (error) { socket.terminate(); reject(error); }
      });
    });
    await connect();
    server.setSecureContext(next);
    await connect();
  }
});
