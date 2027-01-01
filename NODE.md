# Manage node PCs in the browser

Use the [PC Center dashboard](https://pc.openjvspace.com/) on a trusted
computer. The [node setup guide](README.md) covers Windows and Ubuntu.

## Register a PC

1. Sign in, select **Unlock editing**, and enter the private management key
   from the center PC. The dashboard keeps it in memory for this tab.
   Choose **Lock editing** when finished. Leaving the page or 15 minutes
   without a successful management action locks the editor.
2. Click **Add PC**. Give the PC a unique name such as `office`. Start
   with a lowercase letter and use up to 32 lowercase letters, digits or
   hyphens. The same naming rules apply to services.
3. Enter each local HTTP service name and port. For example, enter `web`
   and `3000`, then **Add service** for `api` and `8080`.
4. Click **Create & download**. Save `office.node.json` before closing the
   dialog. Transfer it privately to that PC. The operator saves it as
   `node.json` beside the agent and follows the setup guide.
5. Check that **office** is online and open its app links. Dashboard status
   reflects the agent connection. Each app must also be running on the PC.

The center stores a hash of the node token. If the download is lost, issue
a replacement. Never share the dashboard password or management key with
a node agent. Only connect mutually trusted apps and users.

## Change services on an existing node PC

- **Edit → Save changes** updates the approved service names immediately
  and keeps the current PC credential. Remove a row to stop routing new
  requests to that service. A name marked **needs center approval** is
  present on the PC and can be added to the list. **Missing on PC** means
  the local agent does not advertise the approved name.
- **Edit → Issue a replacement configuration** lets you rename the PC,
  change ports, add apps or replace a lost file. Review every port, including
  any the operator changed locally. Select **Replace & download**. This
  revokes the old credential and disconnects the PC. Transfer the new
  configuration and restart the agent on that PC.
- **Remove** asks for confirmation, revokes the PC credential and closes the
  connection. Applications on the remote PC keep running.

For a port-only change the operator can also edit the [local service
list](README.md#manage-node-services). The center routes by name and does
not change files or launch programs on a remote PC.

See the [center guide](docs/CENTER.md) for local administration and recovery.
