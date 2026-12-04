# 1.1.1

## Added

- First standalone public release of the Windows server manager, multiplayer engine and session gateway. Includes the management interface for online players, activities, broadcast mail, accounts, archives and signed resource packs.
- New installations create an empty instance with unique signing and service credentials. TapTap and Bilibili PC manifests are signed separately.
- The manager has its own signed update channel under **版本更新**.

## Fixed

- Large Poster collections no longer need to be sent in the first inventory response when a player enters the plaza. Equipped Posters remain available at entry, and the full collection retains upgrade and equipment state.
- Includes the session-handling fix for Bilibili PC connections.

## Updating

For the first public release, stop the service, close the manager and back up the entire installation. Merge the contents of the extracted Windows package into the existing installation directory. Open the original manager and start the same instance. Future releases can be checked and installed from the server manager.

## Compatibility

Windows x64 with WebView2 Runtime. Use a compatible miaomiao Journey PC client with the matching channel and resource version. Existing installations retain their accounts, player Keys and saves in their local data directories.

## Acknowledgments

Thanks to [YCLiuge/OF_SF](https://github.com/YCLiuge/OF_SF) for the server behavior reference, [OF_Contracts](https://github.com/YCLiuge/OF_Contracts) for table-game protocol references, and the Lolo, of-ps and miaomiao-launcher contributors. See the repository notices for component licenses.

