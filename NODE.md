# Connect a PC to PC Center

Each PC gets its own private JSON file. The GitHub deploy key stays on
the center. The node needs only its JSON file and the agent for its OS.

1. Start the HTTP apps on the node. Check them locally, for example at
   http://127.0.0.1:3000/ and http://127.0.0.1:8080/.
2. On the **center PC**, run the following in a private folder. Substitute your
   own node name, app names and local port numbers.

   ```sh
   mkdir -p -m 700 "$HOME/pc-node-configs"
   cd "$HOME/pc-node-configs"
   sudo pc-center add office web=3000 api=8080
   ```

3. Use a private transfer such as a USB drive to copy `office.node.json`
   and one archive from the center project's `dist/` folder to the node.
   Choose `pc-node-windows-x64.zip` for Windows or
   `pc-node-linux-x64.tar.gz` for Linux. Keep the JSON file out of GitHub.
   It contains the credential for that one node. Extract the appropriate node
   archive and put the JSON file beside its executable. Each PC needs a unique
   name and config. You do not need Go or port forwarding on the node.
4. From that folder run one command and keep the terminal open.

   **Windows x64 PowerShell**

   ```powershell
   .\pc-relay.exe node .\office.node.json
   ```

   **Linux x64**

   ```sh
   chmod 600 office.node.json
   ./pc-relay node office.node.json
   ```

5. Open https://pc.openjvspace.com/ and sign in with the center account.
   Open **web** or **api** under **office**. The dashboard refreshes every
   20 seconds. A connected node can still have an unavailable app.

The agent uses outbound WSS on port 443 and reconnects automatically. Stop
the foreground process with Ctrl+C. A 401 from the agent means the node
credential was rejected. For a 502 on an app, check the node's local port.
Apps that assume a site root may need a public base path like `/n/office/web/`.

## Add a second PC

Repeat the steps using a different node name. For example, run
`sudo pc-center add workshop web=3000` in the center's private config
folder and transfer `workshop.node.json` to the second PC. Use that
filename in its start command. The same port can be used on both PCs.
The dashboard will show separate links for `/n/office/web/` and
`/n/workshop/web/`. To revoke just the second PC, run
`sudo pc-center remove workshop` on the center.

## Optional Linux system service

On a systemd node, stop the foreground process before running these commands
in the extracted folder. The service reads a private copy of the config.

```sh
sudo install -m 0755 pc-relay /usr/local/bin/pc-node
sudo install -d -m 0700 /etc/pc-node
sudo install -m 0600 office.node.json /etc/pc-node/node.json
sudo install -m 0644 pc-node.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now pc-node
systemctl status pc-node
```

Use `sudo journalctl -u pc-node -n 30` for logs. To change a port, edit
`/etc/pc-node/node.json` and run `sudo systemctl restart pc-node`. To change
service names, issue a replacement configuration on the center.
