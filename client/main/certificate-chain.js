'use strict';

// Shared by Chromium HTTP and Node WebSockets. Only an explicitly pinned
// persistent issuer can authorize a new serving certificate.
const { X509Certificate, createHash } = require('node:crypto');
const { isIP } = require('node:net');
const LEGACY_ISSUER_OID = '2b0601040183bf300103'; // 1.3.6.1.4.1.57264.1.3

function failure(code) { return Object.assign(new Error('Cloud TLS certificate verification failed'), { code }); }
function fingerprint(cert) { return createHash('sha256').update(cert.raw).digest('hex').toUpperCase(); }
function parse(value) {
  let data = value && (value.raw || value.data);
  if (!data || data.length > 32768) throw failure('certificate_mismatch');
  try {
    if (typeof data === 'string' && !data.includes('BEGIN CERTIFICATE')) data = Buffer.from(data, 'binary');
    return new X509Certificate(data);
  } catch (_) { throw failure('certificate_mismatch'); }
}
function checkTime(cert, now) {
  if (now < Date.parse(cert.validFrom)) throw failure('certificate_not_yet_valid');
  if (now >= Date.parse(cert.validTo)) throw failure('certificate_expired');
}
function matchesHost(cert, host) {
  return isIP(host) ? Boolean(cert.checkIP(host)) : Boolean(cert.checkHost(host, { subject: 'never' }));
}

// Read only bounded DER extension containers; X509Certificate owns signature
// parsing/verification. Never scan arbitrary bytes for a public anchor.
function children(data, start = 0, end = data.length) {
  const result = [];
  while (start < end) {
    if (result.length >= 64 || start + 2 > end) throw failure('certificate_mismatch');
    const tag = data[start++]; let size = data[start++];
    if (size & 128) {
      const count = size & 127;
      if (!count || count > 3 || start + count > end || data[start] === 0) throw failure('certificate_mismatch');
      size = 0;
      for (let n = 0; n < count; n++) size = size * 256 + data[start++];
      if (size < 128) throw failure('certificate_mismatch');
    }
    if (start + size > end) throw failure('certificate_mismatch');
    result.push({ tag, start, end: start + size }); start += size;
  }
  return result;
}
function legacyIssuer(raw) {
  const top = children(raw);
  if (top.length !== 1 || top[0].tag !== 48) throw failure('certificate_mismatch');
  const cert = children(raw, top[0].start, top[0].end);
  if (cert.length !== 3 || cert[0].tag !== 48) throw failure('certificate_mismatch');
  const tbs = children(raw, cert[0].start, cert[0].end);
  const containers = tbs.filter(field => field.tag === 163);
  if (containers.length > 1) throw failure('certificate_mismatch');
  if (!containers.length) return null;
  const sequence = children(raw, containers[0].start, containers[0].end);
  if (sequence.length !== 1 || sequence[0].tag !== 48) throw failure('certificate_mismatch');
  let issuer = null;
  for (const extension of children(raw, sequence[0].start, sequence[0].end)) {
    if (extension.tag !== 48) throw failure('certificate_mismatch');
    const fields = children(raw, extension.start, extension.end);
    if (!fields.length || fields[0].tag !== 6) throw failure('certificate_mismatch');
    if (raw.subarray(fields[0].start, fields[0].end).toString('hex') !== LEGACY_ISSUER_OID) continue;
    if (issuer || fields.length !== 2 || fields[1].tag !== 4) throw failure('certificate_mismatch');
    issuer = parse({ raw: raw.subarray(fields[1].start, fields[1].end) });
  }
  return issuer;
}

function verifyPinnedCertificate(certificate, pins, host, now = Date.now()) {
  host = host.replace(/^\[|\]$/g, '');
  const expected = new Set(pins);
  const leaf = parse(certificate);
  checkTime(leaf, now);
  // Keep historical exact leaf pins, including installations without a SAN.
  if (expected.has(fingerprint(leaf))) return true;
  const parent = certificate.issuerCertificate || certificate.issuerCert;
  const issuer = parent ? parse(parent) : legacyIssuer(leaf.raw);
  if (!issuer || !expected.has(fingerprint(issuer))) throw failure('certificate_mismatch');
  checkTime(issuer, now);
  if (leaf.ca || !matchesHost(leaf, host) || leaf.issuer !== issuer.subject || !leaf.verify(issuer.publicKey) ||
      issuer.issuer !== issuer.subject || !issuer.verify(issuer.publicKey) ||
      Date.parse(leaf.validTo) > Date.parse(issuer.validTo)) throw failure('certificate_mismatch');
  // A legacy non-CA anchor can authorize only a direct server leaf for its
  // original hostname, never an intermediate CA or a different server.
  if (!issuer.ca && !matchesHost(issuer, host)) throw failure('certificate_mismatch');
  if (leaf.keyUsage && !leaf.keyUsage.includes('1.3.6.1.5.5.7.3.1')) throw failure('certificate_mismatch');
  return true;
}

module.exports = { verifyPinnedCertificate };
