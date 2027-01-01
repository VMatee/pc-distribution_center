# Connect a PC to PC Center

Share web apps running on an Ubuntu or Windows PC through [pc.openjvspace.com](https://pc.openjvspace.com/). Run one agent per **node PC**. Each **node service** is an HTTP app or API already running on that PC. The agent connects outbound, so a PC behind a router needs no public IP or port forwarding.

| Your PC | Download | Setup |
| --- | --- | --- |
| Windows 10 or 11 · x64 | [Windows ZIP](https://raw.githubusercontent.com/VMatee/pc-distribution_center/main/downloads/pc-node-windows-x64.zip) | [Windows steps](#windows) |
| Ubuntu 22.04 or newer · x64 | [Ubuntu archive](https://raw.githubusercontent.com/VMatee/pc-distribution_center/main/downloads/pc-node-linux-x64.tar.gz) | [Ubuntu steps](#ubuntu) |

[SHA-256 checksums](https://raw.githubusercontent.com/VMatee/pc-distribution_center/main/downloads/SHA256SUMS) · Both downloads are for Intel or AMD 64-bit PCs.

[Manage several services](#manage-node-services) · [Check for updates](#agent-updates)

## Before you start

1. **Check your apps on this PC.** For example, open `http://127.0.0.1:3000/` in a browser. Only share HTTP apps you intend to make available to everyone with the center login.
2. **Ask the center administrator for a private configuration file.** Give them a unique PC name and each app's name and port. For example, request PC `office` with `web` on port `3000` and `api` on port `8080`.
3. **Save the file securely.** The administrator sends a file such as `office.node.json`. It already contains the center address, app ports and a secret token. Use a different file for every PC. Never post it on GitHub or share it with another node.

The agent connects to `wss://pc.openjvspace.com` over outbound port 443. You only need the download for your PC and its configuration file.

## Windows

1. Download the Windows ZIP above. Right-click it, choose **Extract All**, and choose a private folder under your user profile.
2. Copy your configuration into the extracted folder beside `pc-relay.exe`. Rename the copy to **`node.json`**. Show file name extensions in Explorer to avoid `node.json.json`.
3. Double-click **`Start-Node.cmd`**. Keep the window open. Look for `connected as office` with your own PC name.

If you prefer PowerShell, open it in the extracted folder and run this command instead of double-clicking.

```powershell
.\pc-relay.exe node .\node.json
```

**Optional startup at sign-in** — Press **Win + R**, enter `shell:startup`, and put a shortcut to `Start-Node.cmd` in that folder. Keep the extracted files in their original location. Remove the shortcut to disable [automatic startup](https://support.microsoft.com/en-us/windows/experience/startup-boot/configure-startup-applications-in-windows).

## Ubuntu

Save the Ubuntu archive and your private configuration in `~/Downloads`. Replace `office.node.json` below with the filename you received. Run these commands in a terminal.

```bash
mkdir -p -m 700 "$HOME/pc-node"
cd "$HOME/pc-node"
tar -xzf "$HOME/Downloads/pc-node-linux-x64.tar.gz"
install -m 600 "$HOME/Downloads/office.node.json" node.json
./pc-relay node node.json
```

Keep the terminal open and look for `connected as office` with your own PC name. The agent reconnects if the network drops.

<details>
<summary><strong>Optional startup at boot with systemd</strong></summary>

Stop the foreground agent with **Ctrl+C** first. Then install the service from the extracted folder.

```bash
cd "$HOME/pc-node"
sudo install -m 0755 pc-relay /usr/local/bin/pc-node
sudo install -d -m 0700 /etc/pc-node
sudo install -m 0600 node.json /etc/pc-node/node.json
sudo install -m 0644 pc-node.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now pc-node
systemctl status pc-node --no-pager
```

The service uses its own copy of the configuration at `/etc/pc-node/node.json`. Check logs with `sudo journalctl -u pc-node -n 30`. To stop it and disable startup, run `sudo systemctl disable --now pc-node`.

</details>

## Check the connection

Ask the administrator to open the [dashboard](https://pc.openjvspace.com/) and check that your PC shows **Online**. The list refreshes every 20 seconds. Anyone with the center login can open the app links. The table shows where the two example apps appear.

| App on the office PC | Link through PC Center |
| --- | --- |
| `http://127.0.0.1:3000/` | `https://pc.openjvspace.com/n/office/web/` |
| `http://127.0.0.1:8080/status` | `https://pc.openjvspace.com/n/office/api/status` |

To add another PC, repeat these steps with its own name and configuration. Two different PCs can use the same local ports.

## Manage node services

Start the apps with Windows or Ubuntu. The agent routes requests to their existing local HTTP ports and supports WebSocket upgrades. It does not start apps, expose arbitrary TCP ports or forward the center login to an app. All services share the center's browser origin and login. Only connect trusted apps.

For example, the node PC `office` can run `web`, `api` and `inventory` through one connection. To add inventory, first check that `http://127.0.0.1:9000/` works on the PC. Ask the administrator to approve the new name on the center. Then use the commands for your installation below.

**Include every service you want to keep.** The first command replaces the entire service list in the private configuration and preserves the PC's credential. The second checks which configured ports are listening. A listening port does not guarantee a healthy app.

**Windows PowerShell**

```powershell
.\pc-relay.exe set-services .\node.json web=3000 api=8080 inventory=9000
.\pc-relay.exe services .\node.json
```

**Ubuntu terminal**

```bash
./pc-relay set-services node.json web=3000 api=8080 inventory=9000
./pc-relay services node.json
```

Restart the foreground agent with **Ctrl+C** and the original start command. For an installed Ubuntu service, use the following commands instead.

```bash
sudo pc-node set-services /etc/pc-node/node.json web=3000 api=8080 inventory=9000
sudo pc-node services /etc/pc-node/node.json
sudo systemctl restart pc-node
```

Open `https://pc.openjvspace.com/n/office/inventory/` with the center login. Use your own node PC and service names. A port change with the same name needs only a local configuration change and restart.

## Agent updates

Starting with **v1.1.0**, every agent start or service restart checks [the signed GitHub version file](https://raw.githubusercontent.com/VMatee/pc-distribution_center/main/downloads/version.json). The launcher installs a newer agent only after verifying the release signature, archive and executable. The private configuration stays on the node PC. If GitHub is unavailable or an update fails verification, the launcher uses the verified local agent or its bundled version. A running agent stays on its current version until restarted.

| Installation | Check without installing | Apply at startup |
| --- | --- | --- |
| Windows PowerShell | `.\pc-relay.exe check-update` | Close the agent and reopen `Start-Node.cmd` |
| Ubuntu terminal | `./pc-relay check-update` | Stop it and run `./pc-relay node node.json` |
| Ubuntu system service | `sudo env STATE_DIRECTORY=/var/lib/pc-node /usr/local/bin/pc-node check-update` | `sudo systemctl restart pc-node` |

The dashboard shows the running agent version. The `version` command prints the version bundled with the launcher. Automatic updates cover the node executable only. The launcher, startup scripts, service unit and your local apps stay in place.

<details>
<summary><strong>Moving from an older download without the updater</strong></summary>

Install the current package once. Stop the old foreground agent, extract the new package and keep your existing private configuration as `node.json`. Start the new launcher. You do not need a new PC registration.

For an Ubuntu system service, extract the new package, open a terminal in the extracted directory and run the following. This keeps `/etc/pc-node/node.json`.

```bash
sudo install -m 0755 pc-relay /usr/local/bin/pc-node
sudo install -m 0644 pc-node.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl restart pc-node
```

</details>

## Troubleshooting

| What you see | What to check |
| --- | --- |
| Cannot open `node.json` | Check the filename and make sure it is next to the executable. |
| Agent reports HTTP 401 | Ask the administrator to verify or replace this PC's configuration. |
| Dashboard says “missing on PC” | Add the service to the local list and restart the agent. |
| Dashboard says “needs center approval” | Ask the administrator to approve this service name for this PC. |
| Offline or repeatedly reconnecting | Check outbound port 443. Run only one copy of the agent per configuration. |
| Online but an app returns 502 | Check that the app is running on the configured local HTTP port. |
| Page opens but links or assets fail | Set the app's public base path to its route, such as `/n/office/web/`. |

Press **Ctrl+C** to stop an agent running in a terminal. If you lose a configuration file, ask the administrator to revoke it.
