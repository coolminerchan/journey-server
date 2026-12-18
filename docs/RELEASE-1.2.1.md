# 1.2.1

## Added

- Issue a personal connection code for each registered player. Search by UID or nickname, copy a code, or rotate or revoke it independently. The same code works on supported PC and Android clients.
- Enable a separately signed Android channel on an existing world. The online player list now shows the platform reported for each session.

## Fixed

- Opening and café scenes acknowledge the active story objective without granting duplicate progress. The first inventory update after recruitment includes the character's appearance items.
- The game service preserves existing life tool selections and restores missing selections for owned tools. Star board activation, dungeon results and party updates now follow the same rules across platforms.

## Updating

Have players sign out, stop the service and back up the entire installation, including any external instance directories. Install the signed update from **版本更新** (Version Update). For a manual upgrade, close the manager and replace the program files while preserving the existing world, management state, account database and signing identity.

Confirm the instance and public connection addresses. Under **账号与存档 → 玩家连接码**, select **同步并查找老玩家** to synchronize registered players. Send each code privately to its owner. Include the code registry and its companion key in future backups.

## Compatibility

Original PC Keys and both PC channels remain supported. Personal codes require Journey Desk 1.2.1 or a compatible mobile client. Enable or verify the Android channel while the service is stopped. Reverse proxies should forward the connection endpoints and preserve the Authorization header without logging it. See the [hosting guide](https://github.com/coolminerchan/journey-server/blob/v1.2.1/docs/hosting.md) and [component notices](https://github.com/coolminerchan/journey-server/blob/v1.2.1/NOTICE.md).
