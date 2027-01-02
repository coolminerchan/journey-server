# 1.2.5

## Added

- Journey Server now runs on Linux x86-64. The browser console provides service controls, live host metrics, online sessions, account and save management, mail, announcements, events, resource publishing and signed updates. Administrators can sign in with a separate account and password on a dedicated HTTPS site.
- Windows hosts can manage registration and player accounts directly in the desktop console. Both platforms show registration limits, account status and service events.
- Players can create a username and password on the registration page without an invitation. They can copy the public server string into Journey Desk 1.2.6 or Android 0.4.7 and sign in with the same account on either platform.
- Players can retry an interrupted registration in the original browser tab for up to 15 minutes. Hosts can pause registration while existing players continue to sign in.

## Updating

Have players sign out, stop the service and back up the installation and all instance directories. On Windows, open **版本更新** to install the signed update. The updater selects a matching incremental package and can fall back to the complete ZIP. For a manual upgrade, close the manager before merging the complete ZIP into the program directory.

For a new Linux host, download `Journey-Server-1.2.5-Linux-x64.tar.gz` and follow the [Linux setup guide](https://github.com/coolminerchan/journey-server/blob/v1.2.5/docs/linux.md). Use Node.js 24 with its built-in SQLite module, Python 3.11 or later with SQLite, and `flock`. Initialize the instance under a dedicated service account. Future Linux releases use a separate signed update feed.

## Compatibility

Existing connection codes and legacy Keys remain valid. An existing player can continue using those credentials. Registering a new account creates a separate UID. Older invitation links cannot enroll new players.

Self-registration starts disabled. Configure reachable player endpoints and an HTTPS registration site before opening enrollment. Keep the management and registration sites separate. Windows administration is local to the desktop application. On Linux, the recovery key works only on the loopback address. Changing the administrator password signs out all management sessions.

See the [hosting guide](https://github.com/coolminerchan/journey-server/blob/v1.2.5/docs/hosting.md), [registration guide](https://github.com/coolminerchan/journey-server/blob/v1.2.5/docs/remote-management.md) and [component notices](https://github.com/coolminerchan/journey-server/blob/v1.2.5/NOTICE.md). Thanks to the Lolo and OF_SF contributors and everyone who tested this release.
