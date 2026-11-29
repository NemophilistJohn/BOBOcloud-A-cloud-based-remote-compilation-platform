# TLS renewal

BOBOCLOUD keeps the server identity trusted by enrollment links and device/account storage stable while rotating the short-lived HTTPS/WSS serving certificate. No new UI, plaintext recovery endpoint, downloaded trust update, or client-held TLS private key is involved.

## Managed self-signed installations

- First-time automatic bootstrap creates a ten-year self-signed CA root at the existing configured certificate/key paths (normally `<data_dir>/tls/server.crt` and `server.key`). The root fingerprint is the identity published in enrollment links.
- Existing self-signed certificate/key files remain byte-for-byte unchanged and act as the identity anchor. Their original expiration is enforced. An older three-year certificate does not silently gain a ten-year lifespan.
- Serving certificates have fresh P-256 keys and a lifetime of 90 days, capped by the identity's remaining lifetime. Existing DNS/IP aliases are preserved. Renewal starts with 30 days remaining, at startup and every hour thereafter. A server restarted after years offline signs a current certificate directly under the original valid identity.
- `<data_dir>/tls/service.json` contains the current serving chain/key. It is written atomically with owner-only permissions before publishing the new pair in memory. Keep this directory private and writable by the service account. Configured identity keys must be regular files with no world access; `root:bobocloud` `0640` is supported.
- All HTTPS, WebSocket, and DAP listeners read the same in-memory identity. New handshakes receive the new certificate; established connections continue. TLS session tickets are disabled so resumed sessions cannot bypass current-certificate validation.
- Renewal write failures retain the last usable pair and retry hourly. An invalid/corrupted state fails startup; an expired serving certificate or identity fails new handshakes. No automatic downgrade or trust replacement occurs.

Clients validate the serving certificate's raw signature, validity, server hostname, and server authentication usage against the original pinned identity. A client need not be online during renewals: each new leaf is signed directly by the same identity. Historical exact certificate pins remain accepted within their original validity period.

Older automatic installations used self-signed **non-CA** certificates. They remain explicit application identity anchors: the signed serving leaf carries the original **public** certificate in a non-critical extension (`1.3.6.1.4.1.57264.1.3`), because some runtimes omit non-CA issuers from their parsed chain. BOBOCLOUD checks its original fingerprint, self-signature, expiry, original hostname and direct leaf signature. This is application-specific compatibility; generic tools such as `curl --cacert` may reject a non-CA chain. New CA roots use normal certificate chains.

## Upgrade and operational boundaries

1. Update all clients before starting the updated server. Previous clients only compare the presented leaf fingerprint and cannot recognize delegated serving certificates. Updated clients can still connect to the previous server using their existing exact pin.
2. Preserve the configured identity certificate/key and protect backups. Replacing either the identity or its fingerprint requires an explicit trusted enrollment/device flow. Do not delete identity material to resolve an error. The `service.json` serving state must match the configured identity and hostname.
3. Keep the service clock accurate. Certificates are checked for both start and expiration time.
4. External CA-issued configured certificates are served unchanged. Their renewal and reload remain the operator's responsibility; this implementation is not an ACME client. Reverse-proxy TLS termination is likewise managed by the proxy operator.

Root renewal, root replacement/recovery and administrator pages are outside this change. Long absence is transparent only while the original identity is still valid and the current leaf is valid. No TLS or SSH private key is included in invitation links, and SSH/SFTP host-key trust is unchanged.
