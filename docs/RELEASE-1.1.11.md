# 1.1.11

## Added

- Invite-based web registration. Players enter a nickname and a one-time invitation code to create an account and download their individual connection Key. Newly issued Keys work while the instance is running.
- A browser-based administration panel for viewing online players, creating and revoking unused invitations, and starting, stopping, or restarting the selected instance.
- Signed updates from the administration panel. Download and verify an update while the instance is running, then confirm installation. The manager briefly stops the instance to replace program files and resumes the same instance if it was running.

## Updating and compatibility

Have players sign out, stop the instance in the Windows server manager, and back up its directory. Install 1.1.11 from **版本更新** (Version Update), or extract the full Windows x64 package over the same program directory. Existing accounts, saves, and invitation Keys carry over. Players can continue to use Journey Desk 1.1.9.

Open **远程管理** (Remote Management) to enable separate registration and administration listeners. Their default loopback ports are 18490 and 18491, respectively. Use separate HTTPS endpoints for remote access, and restrict the administration endpoint to trusted operators. See the [remote management guide](https://github.com/coolminerchan/journey-server/blob/v1.1.11/docs/remote-management.md).
