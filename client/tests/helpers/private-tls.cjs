'use strict';

const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { X509Certificate, createHash } = require('node:crypto');

function privateTLS({ legacy = false } = {}) {
  const directory = fs.mkdtempSync(path.join(os.tmpdir(), 'bobo-renewal-'));
  const file = name => path.join(directory, name);
  function openssl(...args) {
    const result = spawnSync('openssl', args, { cwd: directory, encoding: 'utf8', windowsHide: true });
    if (result.status !== 0) throw new Error('TLS fixture requires OpenSSL: ' + (result.error || result.stderr));
  }
  try {
    openssl('req', '-x509', '-newkey', 'ec', '-pkeyopt', 'ec_paramgen_curve:P-256', '-nodes',
      '-keyout', 'root.key', '-out', 'root.pem', '-days', '3650', '-subj', '/CN=127.0.0.1',
      '-addext', 'basicConstraints=critical,CA:' + (legacy ? 'FALSE' : 'TRUE'),
      '-addext', 'subjectAltName=IP:127.0.0.1,DNS:cloud.example',
      '-addext', 'keyUsage=critical,' + (legacy ? 'digitalSignature' : 'keyCertSign,cRLSign'));
    const rootPEM = fs.readFileSync(file('root.pem'));
    const root = new X509Certificate(rootPEM);
    const pin = createHash('sha256').update(root.raw).digest('hex').toUpperCase();
    function leaf(name = 'leaf', host = '127.0.0.1', days = 90) {
      openssl('req', '-new', '-newkey', 'ec', '-pkeyopt', 'ec_paramgen_curve:P-256', '-nodes',
        '-keyout', name + '.key', '-out', name + '.csr', '-subj', '/CN=' + host);
      fs.writeFileSync(file(name + '.ext'), 'basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature\nextendedKeyUsage=serverAuth\nsubjectAltName=' + (host === '127.0.0.1' ? 'IP:' : 'DNS:') + host + '\n' +
        (legacy ? '1.3.6.1.4.1.57264.1.3=DER:' + root.raw.toString('hex').match(/../g).join(':') + '\n' : ''));
      openssl('x509', '-req', '-in', name + '.csr', '-CA', 'root.pem', '-CAkey', 'root.key', '-CAcreateserial',
        '-out', name + '.pem', '-days', String(days), '-extfile', name + '.ext');
      const pem = fs.readFileSync(file(name + '.pem'));
      return { cert: Buffer.concat([pem, rootPEM]), key: fs.readFileSync(file(name + '.key')),
        node: { raw: new X509Certificate(pem).raw, issuerCertificate: { raw: root.raw } },
        electron: { data: pem.toString(), issuerCert: { data: rootPEM.toString() } } };
    }
    return { directory, pin, root, rootPEM, leaf, close: () => fs.rmSync(directory, { recursive: true, force: true }) };
  } catch (error) { fs.rmSync(directory, { recursive: true, force: true }); throw error; }
}

module.exports = { privateTLS };
