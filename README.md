# miaomiao Journey Server

A Windows x64 host for miaomiao Journey multiplayer sessions. The desktop manager runs the game engine, serves signed resource manifests and issues individual connection Keys for invited players. The engine supports live rooms and video queues on channel screens and delivers a one-time name badge gift on login.

## Setup

1. Download the Windows x64 server package from [Releases](https://github.com/coolminerchan/journey-server/releases).
2. Extract the complete package to a writable folder. Run `服务端管理.exe`. Install the [Microsoft Edge WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/consumer/) if Windows requests it.
3. On first launch, the manager creates an empty world, a SQLite database, per-instance keys and signed manifests for two PC channels (`cn-pc` and `cn-bilibili-pc`) and a separate Android channel (`cn-android`). Use a personal [connection code](docs/connection-codes.md) across platforms. Legacy Key files are platform-specific. See the [Android channel guide](docs/android.md) for setup and existing instances. Open **运行概览 → 检查配置** and start the service.
4. To invite another computer, configure your network and the advertised connection addresses, then copy one personal code per player. See the [hosting guide](docs/hosting.md).

## Usage

- **运行概览** starts, checks and stops the gateway and engine.
- **在线玩家** shows connected players for the selected instance.
- **远程管理** enables invite-based web registration and a separate administration panel for player status, service controls, and signed updates. See the [remote management guide](docs/remote-management.md).
- **全服邮件** previews a message, its recipients and attachments before sending.
- **烟花与公告** schedules plaza fireworks for in-game 19:00 and sends scrolling notices to online players. Enter dates in Beijing time and preview the actual show time before confirming.
- **活动档期** controls the events available to players.
- **资源发布** signs and serves a numbered resource pack.
- **账号与存档** manages accounts, archive previews, supplements, backups and individual player Keys. Search by in-game nickname, UID or registration name. **导出全部 Excel** saves the complete roster and connection code status without exporting any codes.
- **版本更新** checks the server's signed release feed and installs a verified update after shutdown.
- Garden Plaza and ROTA Grand Stage public channels each have a video screen. Players on Journey Desk 1.1.8 or later can use current-channel chat to select and stop videos. In Garden Plaza, `/传送屏幕` brings the screen in front of the player.
- Players using a compatible Studio tool can pair through in-game chat and place temporary furniture for others in the same map and channel. Leaving the channel clears the departing player's set.

Players connect with the separate [miaomiao Journey client](https://github.com/coolminerchan/journey-desk). Keep local accounts, access codes, signing keys and saves private.

## Updating

Users of an earlier host package can install this release from **版本更新**, or extract the full package over the same directory after stopping the service, closing the manager and backing up the whole directory. If the manager detects a different instance after a move, compare the database paths and account counts in the overview before selecting one. Keep private migration backups outside the program directory. See the [1.2.2 release notes](docs/RELEASE-1.2.2.md).

## Source and issues

The repository includes the Go engine, session gateway, Windows WebView2 host, management interface and updater. See the [build guide](docs/build.md) and [component notices](NOTICE.md). Include the server and player versions, client channel and error text in an issue. Remove account identifiers, access codes, addresses and personal files from diagnostics before sharing them.

## Credits

- [YCLiuge/OF_SF](https://github.com/YCLiuge/OF_SF) provided a reference for gameplay behavior and server operations during our implementation review. [OF_Contracts](https://github.com/YCLiuge/OF_Contracts) provided the table-game protocol reference.
- [BanterSR/Lolo](https://github.com/BanterSR/Lolo) provided the engine foundation. [byzp/of-ps](https://github.com/byzp/of-ps) contributed protocol definitions and mappings.
- [inori-dream/miaomiao-launcher](https://github.com/inori-dream/miaomiao-launcher) contributed archive-reading tools.
- Thank you to **雪蓉水儿** and **来块薄荷塘** for playtesting.

