# Remote management and web registration

1. In the Windows server manager, save the public resource, dispatch, and game gateway addresses for the current instance under **服务器连接地址** (Server Connection Addresses).
2. Open **远程管理** (Remote Management) and enable the two listeners. Registration listens on `127.0.0.1:18490` and administration on `127.0.0.1:18491` by default. For remote access, configure the corresponding HTTPS addresses and forward them to the two separate listeners. Use a private or identity-protected administration endpoint.
3. Generate an administration key from the desktop manager and save it when it appears. Open the administration URL in a browser and enter this key. Generating a new key invalidates the previous key.
4. Start the instance, create an expiring invitation in the browser, and share the registration URL and invitation code with the player. The player enters a nickname and downloads a connection Key for Journey Desk. If a response is interrupted, retry within 15 minutes from the same tab using the same invitation and nickname. An invitation creates one account.

The administration panel shows the selected instance, connected players, and update progress. Downloading a signed update can run while players are online. Installation briefly stops the instance and then restarts it if it was running. Use the instance backup tool before installing a server update.

## Recovery and capacity

Use the search and status filters to find a pending registration. If the player loses the tab or a Key, verify their identity, stop the instance and use the reissue action on the Windows overview. Enter the same UID twice and save to a new file. The old Key stops working. Deliver the replacement privately.

The connection count includes sessions reserved for reconnection. The desktop manager accepts a limit of 1–256 and a grace period of 1–240 seconds while stopped. Choose a limit that fits the host. After an abnormal stop, check the instance and backup before acknowledging the warning in the desktop manager.
