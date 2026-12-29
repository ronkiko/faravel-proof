# Independent VPS2 deployment

This procedure owns only the Proof vhost/service, not Faravel infrastructure.
Requires explicit host-owner approval. Never modify the existing Blockchain
vhost or restart its Gateway. Use `nginx -t` before graceful Nginx reloads.

## Owned objects

- `/opt/faravel-proof/releases/<binary-sha256>/faravel-proof` (root, 0755)
- `/opt/faravel-proof/current` (selection symlink)
- `/etc/systemd/system/faravel-proof.service`
- `/etc/faravel-proof/` (root, 0700): wallet.key / rpc.token (0600), proof.env
- `/var/lib/faravel-proof/` (faravel-proof, 0700): original journal and RPC budget
- `/etc/nginx/conf.d/faravel-proof.conf`
- `/etc/nginx/faravel-proof/proof.location.conf`
- `/var/lib/faravel-proof-acme/` (public ACME webroot, contains no secrets)
- `/etc/letsencrypt/live/dapps.faravel.app/` and its independent renewal lineage
- `/etc/letsencrypt/renewal-hooks/deploy/faravel-proof-reload`
- dedicated system account `faravel-proof`

## Order

1. Record resources, Gateway PID/start time, active site/config/asset hashes.
   Start bounded continuous ordinary authenticated `eth_chainId` traffic.
2. Build/test locally. Stop the original local Proof backend before copying
   its wallet and complete journal; no other writer may use the wallet.
3. Publish verified source on `rc3` in the separate repository.
4. Transfer the exact hashed static binary, unit, configs and existing custody
   over strict-host-key SSH. Do not send secret values through argv/output.
   Retain the protected local original custody as offline recovery.
5. Create the dedicated user and owner-only state, load secrets via systemd
   credentials. Validate unit; start only the Proof service.
6. Install `dapps.http.conf` as the new Proof vhost. Syntax-check and reload
   Nginx. Obtain an independent certificate using the existing ACME account:
   `certbot certonly --webroot -w /var/lib/faravel-proof-acme -d dapps.faravel.app
   --cert-name dapps.faravel.app --non-interactive --agree-tos`.
   Do not use the Nginx installer plugin or standalone mode.
7. Install `dapps.conf`, syntax-check and gracefully reload. Keep the ACME
   route for renewal. A root-owned deploy hook must run `nginx -t` before
   `systemctl reload nginx`, only for this certificate lineage.
8. Check HTTPS, health, assets/deep links, historical proof and one bounded new
   real registration, receipt and unchanged read quota. Confirm resource use,
   continuous RPC success and unchanged Gateway identity/site/config hashes.

No contract deployment, validators, network reset or Gateway restart is part
of this procedure. Do not install compilers or Go dependencies on the VPS.

## Recovery and maintenance

On failure stop/disable **only** `faravel-proof.service`, move its new
`faravel-proof.conf` out of `conf.d`, syntax-check and reload Nginx.
Retain wallet, journal, counters, certificate and immutable binary for diagnosis;
never resend ambiguous transactions. Existing Blockchain files are untouched.

For updates build/test/publish a new exact revision and binary generation,
switch `current`, restart only Proof, and verify health/proof reads.
For rollback select the previous **daily-quota-compatible** binary, retaining
current state. Do not roll back to the historical one-slot demonstration.
Adjust only `/etc/faravel-proof/proof.env` for quotas, then restart Proof.

Custody backup contains sensitive credentials: copy wallet, journal and counter
together into owner-only protected storage. Do not add these to this repo.
