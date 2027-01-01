# PC Center

The center is a Go HTTP relay. On this machine, `pc-center.service` starts at
boot and listens on `127.0.0.1:65189`. The existing Cloudflare Tunnel points
`pc.openjvspace.com` at `http://localhost:65189`. Leave the origin HTTP Host
header unchanged. There is no need to open an inbound firewall port.

## Sign in

Visit [the dashboard](https://pc.openjvspace.com/) or use
[loopback](http://127.0.0.1:65189/) on the center itself. Sign in as
`admin`. Display the generated password privately on the center with
`sudo pc-center password`. To replace it, run `sudo pc-center rotate-password`
and retrieve the new value. The account gives access to all registered apps.
Node registration and removal happen only in the local terminal.

## Connect your first PC

See [the node guide](../NODE.md) for Windows and Linux. Run this example on
the center from a private folder, replacing the example names and ports.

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
- To rotate a node key or change the allowed names, remove that node and
  register it again in a fresh private directory. Replace its config and
  restart the agent. Existing config files are never overwritten by `add`.
- To change a port but keep an existing name, edit the node's config locally
  and restart just that node.
- `systemctl status pc-center` and `sudo journalctl -u pc-center -n 50` show
  service state and recent logs. A dropped link can log EOF before reconnect.
- `sudo systemctl disable --now pc-center` stops the center and disables boot
  startup. `sudo systemctl enable --now pc-center` reverses that operation.

The center stores its browser password and node token hashes under
`/etc/pc-center/center.json`. Protect that file and the exported node configs.
Each node file contains a bearer token. Revoke it if a copy is lost. Keep
each config on just one running node to avoid competing reconnects.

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

Run `make downloads` to refresh both public archives and the checksum file
in `downloads/` before publishing an agent update. Review the archive contents
and commit those three files together. Keep private configurations outside the
repository.
