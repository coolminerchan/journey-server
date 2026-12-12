# 1.2.0

## Added

- The overview shows the instance ID, database location, account counts, disk space and connection capacity. If the selected instance differs from the one beside the manager, compare both before starting the service.
- Create a private migration backup from the desktop manager. Reissue a lost player Key for the same UID while the instance is stopped. Reissuing invalidates the previous Key and leaves the character intact.
- Monitor active and reconnecting sessions and adjust the session limit and reconnect window. The default limit is now 64 sessions.
- Search web registrations by UID or nickname, filter by status and page through results. An interrupted registration can resume for 15 minutes in the same browser tab with the original invitation and nickname.

## Fixed

- The manager reports shutdown save progress and pauses updates after an abnormal exit. Update recovery checks that the original instance and game gateway are listening before reporting success.
- Changing a registration form clears the previous download. Revoked unused invitations release capacity immediately.
- Draw costs, rewards and related achievement progress are saved together. Claim All leaves unread announcements without attachments untouched.
- Daily quest processing scales better for long-running saves. Ordinary saves retain their original creation time.

## Updating

Have players sign out, stop the service normally and back up the entire server directory. Install the signed update from **版本更新** (Version Update). For a manual upgrade, close the manager and extract the Windows x64 program files into the existing server directory. Keep the original world and management state together. Confirm the instance and account counts before accepting players.

## Compatibility

Existing accounts, saves and player Keys carry over. [Journey Desk 1.2.0](https://github.com/coolminerchan/journey-desk/releases/tag/v1.2.0) includes the matching single-player improvements. See the [remote management guide](https://github.com/coolminerchan/journey-server/blob/v1.2.0/docs/remote-management.md) for registration and administration.
