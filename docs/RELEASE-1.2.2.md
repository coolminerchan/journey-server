# 1.2.2

## Added

- Search the active instance by in-game nickname, player UID or registration name under **账号与存档 → 玩家连接码**. Check the UID before revealing or copying a personal connection code.
- Export all registered players to an Excel workbook with their nicknames, UIDs, registration names, connection code status and nickname status. The workbook excludes sign-in codes.

## Fixed

- The player list distinguishes in-game nicknames from registration names. It indicates when a character has no saved name or the nickname is temporarily unavailable.
- A revealed code is hidden after 90 seconds. Press Escape to hide it immediately.

## Updating

Have players sign out, stop the service and back up the installation and any external instance directories. Open **版本更新** to install the signed update. For a manual upgrade, close the manager and replace the program files while preserving the existing world, management state, account database and signing identity.

## Compatibility

This release keeps the game engine, gateway and client channels from 1.2.1. Existing personal connection codes and legacy Keys remain valid. Protect exported workbooks as private player information. See the [connection guide](https://github.com/coolminerchan/journey-server/blob/v1.2.2/docs/connection-codes.md) and [component notices](https://github.com/coolminerchan/journey-server/blob/v1.2.2/NOTICE.md).
