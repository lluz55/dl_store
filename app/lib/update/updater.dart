import 'dart:io';

import 'package:dl_installer/dl_installer.dart';
import 'package:path_provider/path_provider.dart';

import '../data/models.dart';
import '../data/prefs.dart';
import '../net/api.dart';
import 'notifications.dart';

/// An installed app with a newer release in the channel the user follows.
class UpdateInfo {
  UpdateInfo(this.app, this.release, this.installed);
  final StoreApp app;
  final Release release;
  final int installed;
}

/// Pure decision: which installed apps have something newer.
List<UpdateInfo> computeUpdates(
  List<StoreApp> apps,
  Map<String, int> installed,
  String Function(String package) channelOf, {
  int sdk = 1 << 30,
}) {
  final out = <UpdateInfo>[];
  for (final a in apps) {
    final have = installed[a.package];
    if (have == null) continue;
    final latest = a.latestFor(channelOf(a.package), sdk: sdk);
    if (latest != null && latest.versionCode > have) out.add(UpdateInfo(a, latest, have));
  }
  return out;
}

/// Shared by the UI and the background worker: refresh the catalog, find
/// updates, pre-download them (sha256-checked) and notify once per version.
class Updater {
  Updater(this.api, this.prefs);
  final StoreApi api;
  final Prefs prefs;

  static Future<Directory> apkDir() async {
    final d = Directory('${(await getApplicationCacheDirectory()).path}/apks');
    await d.create(recursive: true);
    return d;
  }

  static Future<File> apkFile(String package, int vc) async => File('${(await apkDir()).path}/$package-$vc.apk');

  Future<List<UpdateInfo>> check({bool predownload = true, bool notify = true}) async {
    final apps = await api.catalog();
    await prefs.saveCatalog(apps);
    await prefs.setLastCheck(DateTime.now());
    final installer = PlatformInstaller.instance;
    final installed = await installer.installedVersions([for (final a in apps) a.package]);
    final updates = computeUpdates(apps, installed, prefs.channelOf, sdk: await installer.sdkInt());

    final keep = <String>{};
    for (final u in updates) {
      final f = await apkFile(u.app.package, u.release.versionCode);
      keep.add(f.path);
      if (predownload && !await f.exists()) {
        try {
          await api.download(u.release, f);
        } catch (_) {
          continue; // try again next round
        }
      }
      if (notify && prefs.notifiedVersion(u.app.package) < u.release.versionCode) {
        await Notifications.updateReady(u);
        await prefs.setNotified(u.app.package, u.release.versionCode);
      }
    }
    // Drop APKs nobody needs any more (installed, superseded or channel changed).
    await for (final e in (await apkDir()).list()) {
      if (e is File && !keep.contains(e.path) && !e.path.endsWith('.part')) {
        await e.delete().catchError((_) => e);
      }
    }
    return updates;
  }

  /// Downloads if needed and hands the APK to the system installer.
  Future<void> install(StoreApp app, Release r, {void Function(double)? onProgress}) async {
    final f = await apkFile(app.package, r.versionCode);
    if (!await f.exists()) await api.download(r, f, onProgress: onProgress);
    await PlatformInstaller.instance.install(f.path, app.package);
  }
}
