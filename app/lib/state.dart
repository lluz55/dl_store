import 'dart:async';

import 'package:dl_installer/dl_installer.dart';
import 'package:flutter/foundation.dart';

import 'data/models.dart';
import 'data/prefs.dart';
import 'data/vault.dart';
import 'net/api.dart';
import 'net/dlconn.dart';
import 'nostr/keys.dart';
import 'update/background.dart';
import 'update/notifications.dart';
import 'update/push.dart';
import 'update/updater.dart';

enum Phase { loading, signedOut, ready }

/// Per-app install progress shown in the UI.
class Busy {
  Busy(this.label, [this.progress]);
  final String label;
  final double? progress;
}

class AppState extends ChangeNotifier {
  AppState(this.vault, this.prefs) : api = StoreApi(vault) {
    updater = Updater(api, prefs);
    _statusSub = PlatformInstaller.instance.statuses.listen(_onInstallStatus);
  }

  final SecureVault vault;
  final Prefs prefs;
  final StoreApi api;
  late final Updater updater;
  StreamSubscription? _statusSub;
  ReleasePush? _push;

  Phase phase = Phase.loading;
  Me? me;
  List<StoreApp> apps = [];
  Map<String, int> installed = {};
  int sdk = 0;
  bool canInstall = true;
  bool refreshing = false;
  String? error;
  final Map<String, Busy> busy = {};

  /// Set by main when a notification asked to install a package.
  String? pendingInstall;

  List<UpdateInfo> get updates => computeUpdates(apps, installed, prefs.channelOf, sdk: sdk);

  Future<void> start() async {
    sdk = await PlatformInstaller.instance.sdkInt();
    final keys = await vault.keys();
    if (keys == null) {
      phase = Phase.signedOut;
      notifyListeners();
      return;
    }
    apps = prefs.cachedCatalog();
    phase = Phase.ready;
    notifyListeners();
    await BackgroundUpdates.schedule(prefs.checkHours);
    unawaited(refresh());
  }

  /// Validates the nsec, logs in through both layers and stores the key only
  /// if the store accepted it.
  Future<void> signIn(NostrKeys keys) async {
    await vault.saveKeys(keys);
    await vault.saveSession(null);
    try {
      me = await api.me();
    } catch (e) {
      // Keep nothing from a failed login.
      await vault.wipe();
      rethrow;
    }
    await vault.saveUserName(me!.name);
    if (me!.storePubKey.isNotEmpty) await prefs.setStorePubKey(me!.storePubKey);
    // Go to the catalog first. The permission dialog's future may never
    // complete on some devices, so it must not gate the screen change.
    phase = Phase.ready;
    notifyListeners();
    unawaited(_afterSignIn());
  }

  Future<void> _afterSignIn() async {
    try {
      await Notifications.requestPermission().timeout(const Duration(seconds: 30));
    } catch (_) {}
    try {
      await BackgroundUpdates.schedule(prefs.checkHours).timeout(const Duration(seconds: 15));
    } catch (_) {}
    await refresh();
  }

  Future<void> signOut() async {
    _push?.stop();
    await BackgroundUpdates.cancel();
    await vault.wipe();
    await prefs.clear();
    apps = [];
    me = null;
    phase = Phase.signedOut;
    notifyListeners();
  }

  Future<void> refresh() async {
    if (refreshing) return;
    refreshing = true;
    error = null;
    notifyListeners();
    try {
      me ??= await api.me();
      if (me!.storePubKey.isNotEmpty) await prefs.setStorePubKey(me!.storePubKey);
      canInstall = await PlatformInstaller.instance.canInstall();
      // Pre-download updates but do not notify: the user is looking at them.
      await updater.check(notify: false);
      apps = prefs.cachedCatalog();
      await refreshInstalled();
      _startPush();
    } on DlConnException catch (e) {
      error = e.message;
    } on ApiException catch (e) {
      error = e.notRegistered
          ? 'Esta chave não está cadastrada na loja. Envie sua npub para o administrador.'
          : e.message;
    } catch (e) {
      error = 'Sem conexão com a loja ($e)';
    } finally {
      refreshing = false;
      notifyListeners();
    }
  }

  Future<void> refreshInstalled() async {
    installed = await PlatformInstaller.instance.installedVersions([for (final a in apps) a.package]);
    canInstall = await PlatformInstaller.instance.canInstall();
    notifyListeners();
  }

  void _startPush() async {
    final store = prefs.storePubKey;
    final keys = await vault.keys();
    if (store == null || store.isEmpty || keys == null || _push != null) return;
    _push = ReleasePush(keys, store)..start((_) => refresh());
  }

  void pausePush() {
    _push?.stop();
    _push = null;
  }

  Future<void> launch(String package) => PlatformInstaller.instance.launch(package);

  Future<void> openInstallSettings() => PlatformInstaller.instance.openInstallSettings();

  Future<void> setChannel(String package, String channel) async {
    await prefs.setChannel(package, channel);
    notifyListeners();
  }

  Future<void> install(StoreApp app, Release r) async {
    if (!canInstall) {
      await PlatformInstaller.instance.openInstallSettings();
      return;
    }
    busy[app.package] = Busy('Baixando', 0);
    notifyListeners();
    try {
      await updater.install(
        app,
        r,
        onProgress: (p) {
          busy[app.package] = Busy('Baixando', p);
          notifyListeners();
        },
      );
      busy[app.package] = Busy('Instalando');
      notifyListeners();
      await Notifications.cancel(app.package);
    } catch (e) {
      busy.remove(app.package);
      error = 'Falha ao instalar ${app.name}: $e';
      notifyListeners();
    }
  }

  Future<void> installAllUpdates() async {
    for (final u in updates) {
      await install(u.app, u.release);
    }
  }

  void _onInstallStatus(InstallStatus s) async {
    switch (s.status) {
      case 'pending':
        busy[s.package] = Busy('Confirme a instalação');
      case 'success':
        busy.remove(s.package);
      default:
        busy.remove(s.package);
        if (s.status != 'aborted') error = 'Instalação falhou: ${s.message ?? s.status}';
    }
    await refreshInstalled();
  }

  @override
  void dispose() {
    _statusSub?.cancel();
    _push?.stop();
    super.dispose();
  }
}
