# Register a PC for a node operator

For Windows and Ubuntu downloads and setup on the other PC, see the
[node setup guide](README.md). These registration steps run on the center.

1. Get the PC's name and the local HTTP ports the operator wants to share.
   Give each PC a unique name. Use lowercase letters, numbers and hyphens.
   Start each name with a letter and keep it within 32 characters.
2. Issue a private configuration. This example registers two apps.

   ```sh
   mkdir -p -m 700 "$HOME/pc-node-configs"
   cd "$HOME/pc-node-configs"
   sudo pc-center add office web=3000 api=8080
   ```

3. Send only `office.node.json` through a private channel, such as a USB
   drive. It contains the token for this PC. The operator can download the
   agent from the public setup guide. Keep the center login, SSH keys and
   other node files on the center.
4. Sign in to [PC Center](https://pc.openjvspace.com/) and open each app
   after the operator starts the agent. All apps share one origin and login.
   Only add trusted PCs and apps.

Register another PC with a separate name, for example
`sudo pc-center add workshop web=3000`. To revoke it, run
`sudo pc-center remove workshop`. See the [center guide](docs/CENTER.md)
for administration and updates.

## Change services on an existing node PC

To approve a third service, first review the names on the center, then supply the complete list of names to keep.

```sh
sudo pc-center list
sudo pc-center services office web api inventory
```

This reloads the center without changing the node token. Omit a name to stop routing new requests to that service. For an immediate disconnect of all active streams, revoke the node with `sudo pc-center remove office`.

Have the node operator configure the [matching names and local ports](README.md#manage-node-services) and restart the agent. The center only approves names. The node PC owns the port mappings. An app that moves to a new port under the same name needs no change here.
