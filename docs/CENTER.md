# PC Center

The center is a Go HTTP relay. On this machine, `pc-center.service` starts at
boot and listens on `127.0.0.1:65189`. The existing Cloudflare Tunnel points
`pc.openjvspace.com` at `http://localhost:65189`. Leave the origin HTTP Host
header unchanged. There is no need to open an inbound firewall port.

## Sign in

Visit [the dashboard](https://pc.openjvspace.com/) or use
[loopback](http://127.0.0.1:65189/) on the center itself. Sign in as
`admin`. The default random login password is available locally with
`sudo pc-center password` until a custom password is set. The account
gives access to all registered apps. Select **Unlock editing** and enter
the separate management key to make changes. A local administrator can
retrieve the key with `sudo pc-center management-key`. Keep both secrets
private and select **Lock editing** when finished.

### Change the password or management key

1. Open **Security** (the shield on narrow screens). Unlock editing if prompted.
2. For **Admin password**, confirm the current admin password and enter
   the new one twice. Use 15–128 characters. Save it in your password manager,
   click **Change password**, and sign in again. Other browsers must supply
   the new password on their next request. Existing streams are unaffected.
3. For **Management key**, confirm the current admin password and click
   **Generate & download key**. Store the new file privately and discard
   stale copies. Previous keys immediately lose permission to make changes.
   The dashboard password and node credentials stay unchanged.

The management key alone cannot change the login. A custom login password
is stored as a salted PBKDF2 verifier. It cannot be displayed again. If lost,
a local administrator can reset it with `sudo pc-center rotate-password` and
retrieve the new random password with `sudo pc-center password`.

## Connect your first PC

Follow the [web registration guide](../NODE.md). The dashboard supports
registration, approval changes, credential replacement and revocation
without a terminal. The local CLI is also available. For example, from a
private folder on the center, run the following command.

```sh
sudo pc-center add office web=3000 api=8080
```

Send only the generated `office.node.json` and the appropriate archive from
`dist/` to that PC over a private channel. The archives contain no tokens.
Use a different name for each PC. Start the agent on the PC that runs the
apps. Each agent connects to `wss://pc.openjvspace.com/connect/<name>`.
It needs outbound TCP 443 and a valid system trust store. One connection
carries multiple concurrent HTTP requests and WebSocket upgrades.

| Browser URL | Destination on the office PC |
| --- | --- |
| https://pc.openjvspace.com/n/office/web/ | http://127.0.0.1:3000/ |
| https://pc.openjvspace.com/n/office/api/status | http://127.0.0.1:8080/status |

The dashboard lists registered nodes, online status and links to services.
The public `/healthz` endpoint returns only `ok` and checks the center alone.

## Administration

- `sudo pc-center list` lists registered nodes and allowed service names.
- `sudo pc-center remove office` revokes its token and disconnects it.
- `sudo pc-center services office web api inventory` replaces all approved
  names for office. See [service changes](../NODE.md#change-services-on-an-existing-node-pc).
- To rotate a node key, remove the node and register it again in a fresh
  private directory. Replace its config and restart the agent. Existing
  config files are never overwritten by `add`.
- To change a port but keep an existing name, edit the node's config locally
  and restart just that node.
- `systemctl status pc-center` and `sudo journalctl -u pc-center -n 50` show
  service state and recent logs. A dropped link can log EOF before reconnect.
- `sudo systemctl disable --now pc-center` stops the center and disables boot
  startup. `sudo systemctl enable --now pc-center` reverses that operation.

The root-managed `/etc/pc-center/center.json` holds the hostname and paths
for the private login record (`/var/lib/pc-center/login.json`), management
key (`/var/lib/pc-center-key/management-key.txt`) and node registry
(`/var/lib/pc-center/nodes.json`). The installer migrates older configurations
without changing the active credentials. The registry contains token hashes,
approvals and the most recently issued port mappings. Back up all four files
privately and protect downloaded node files. A local symbolic link to the
active key will follow rotations, whereas an ordinary copy will become stale.
Web and CLI edits use the same file lock and replace the registry atomically.
Running agents continue serving requests during an approval change.
Each node file contains a bearer token. Revoke it if a copy is lost. Keep
each config on just one running node to avoid competing reconnects.

## Measure latency

Choose the pulse icon on an online PC, unlock editing and select **Run test**.
The dashboard times a browser request to the center, then a separate ping
over the live node connection. The ping excludes the local HTTP app.
Compare these readings with the time to first byte for a specific app page.
The `pc-relay` entry in its Server-Timing response header measures the
center's wait for upstream headers, including the round trip to the node
and app processing. Avoid adding the ping to that figure a second time.

Only one agent may use a PC registration at a time. A second connection
gets HTTP 409 while the original connection is live. Check for a foreground
agent running alongside an automatic startup task or service. Use separate
registrations for separate PCs. After an abrupt network loss, the agent may
need to wait for the existing session to time out before reconnecting.

## Compatibility and trust

- Use only mutually trusted nodes, apps and users. All services share one
  browser origin and one login. Path prefixes do not isolate apps from one
  another. HTTP Basic uses the Authorization header, which is stripped before
  proxying. Apps needing their own Authorization header need a different
  authentication design.
- The relay strips the route prefix and sets X-Forwarded-Prefix,
  X-Forwarded-Host and X-Forwarded-Proto. It adjusts root-relative redirects
  and cookie paths. Set the app's external base URL for links, scripts and
  WebSockets. HTML and JavaScript bodies are passed through unchanged.
- Local upstreams must speak HTTP on the node's IPv4 loopback. Only map
  intended web apps. Raw TCP/UDP, SSH, remote desktops and local TLS
  upstreams are outside this version.
- Keep HTTPS enabled and bypass custom cache rules for this hostname.
  Do not put a browser-only login challenge on the node connection path.
  Public requests and node connections pass through Cloudflare, which
  terminates TLS. The [WebSocket documentation](https://developers.cloudflare.com/network/websockets/)
  explains why the agent keeps the connection alive and reconnects.

## Build and update

On this Ubuntu machine, Go 1.26.8 builds the relay. Python 3 is used only by
the local admin command. Rebuild and reinstall from the repository root with the
following commands. Reinstalling preserves existing keys and restarts the
center. Connected nodes will reconnect.

```sh
make test
make build packages
sudo ./install-center.sh
```

The installer creates the dedicated system user, config directory, command
files in `/usr/local/bin` and the systemd unit. The unit sets a 96 MiB Go
memory target and a 160 MiB systemd limit. Size these for actual workloads.
Check `systemctl show pc-center -p MemoryCurrent -p MemoryPeak` under load.

## Publish an agent update

1. Increase `Version` in `internal/release/release.go`. Use three numeric
   components, for example `1.1.1`. Keep the `node-local CONFIG` entry point
   compatible with older launchers. Never reuse a published version.
2. On the signing PC run `make test build downloads`. The release tool signs
   the version and SHA-256 digests of both archives and executables using
   the Ed25519 signing key outside the repository. Back up the signing key
   securely. It is separate from the SSH deploy key. Losing it requires
   distributing a new trusted launcher manually.
3. Review the changes, verify the archive contents and run
   `(cd downloads && sha256sum -c SHA256SUMS)`. Publish the source, two
   archives, SHA256SUMS and version.json together on GitHub's main branch.
   The updater verifies the signed manifest with `internal/release/signing.pub`
   embedded in the launcher. A mismatched archive is rejected. If GitHub
   caches different revisions temporarily, retry the next start.
4. On a test node run `check-update`, restart and check the dashboard version.
   Nodes only switch to a newer stable version. To revert a faulty release,
   publish a fixed build under a higher version. For local recovery run
   `./pc-relay node-local node.json` to use the bundled agent without updating.

Updates are stored under the current user's configuration directory in
`pc-center-node/updates`, or in `/var/lib/pc-node/updates` for the Ubuntu
system service. The installed launcher stays in place and verifies the selected
version on each start. The center service never auto-updates. Reinstall it
on the center separately when center code changes.
