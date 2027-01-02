# Hosting and upgrades

See the [server sizing notes](server-sizing.md) for initial capacity estimates and measured memory use.

Run `服务端管理.exe` in a writable Windows x64 directory. First launch prepares a local instance. Use the configuration check on the overview page before starting. The original PC game and the player launcher are installed separately on each player's computer.

## Connect players

Enable **注册管理** only after configuring reachable player endpoints. Share the separate HTTPS registration link with players. The Windows application now handles account management locally. For a Linux deployment see [the web manager guide](linux.md).

The default instance uses loopback ports 18443 for resources and sessions, 50161 for dispatch, and 50160 for game traffic. The account verification endpoint at 18089 stays on loopback. Use a private network or configure your own HTTPS and game TCP forwarding. Supply the reachable API URL, dispatch URL and game address under **账号与存档 → 服务器连接地址**. When using a gateway relay, stop the service and set `GateWay.OuterIp` and `GateWay.OuterPort` in `world/game/config.json` to the address reachable by players. Keep `OuterAddr` bound to the local listener. Check the configuration and open **账号与存档 → 玩家连接码 → 同步并查找老玩家**. Confirm each UID before sending its personal code privately. Older launchers can still import a platform-specific Key.

For player accounts, forward the registration site and `POST /api/account/login` to the registration listener. Preserve the original Host with its port and the browser Origin. See [registration and management](remote-management.md) for the full route list.

If you use a reverse proxy, keep your existing resource, session and dispatch routes. Forward both `POST /api/connection/pc` and `POST /api/connection/android` on the same HTTPS host as your resource and session API. Preserve the Authorization request header and exclude it from request logs. Keep the verification and management ports private.

For the Android channel, stop the service and choose **启用安卓渠道** or **核对安卓渠道**. See the [Android setup guide](android.md) and [connection code guide](connection-codes.md).

## Keep the same world

Stop the service with the GUI, close the window and back up the entire host folder. For the first upgrade from an earlier package, open the Windows ZIP, enter its top-level folder and merge its contents beside the existing `服务端管理.exe`. Leave the existing instance in the same directory. Its database, account mapping, signing identity, tunnel settings and previously exported Keys are still needed. Open the original entry, run the configuration check and start the instance. A backup can be restored to its original directory with the manager closed.

The signed updater manages program files in the release inventory. Keep host data, custom inputs and exports in `world`, `state` or a separate data directory. The manager keeps its update downloads outside the portable host directory. The public release feed is independent of the player launcher.


Back up the account file together with its .codes.key and .codes.json companions. Restore them as a set. Rotating a code leaves the old Key file and any active sessions unchanged.
