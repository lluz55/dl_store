import 'dart:convert';

import 'package:shared_preferences/shared_preferences.dart';

import 'models.dart';

/// Non-secret settings and caches.
class Prefs {
  Prefs(this._p);
  final SharedPreferences _p;

  static Future<Prefs> load() async => Prefs(await SharedPreferences.getInstance());

  /// Reload values written by the other isolate (background worker).
  Future<void> reload() => _p.reload();

  String channelOf(String package) => _p.getString('channel:$package') ?? 'stable';
  Future<void> setChannel(String package, String channel) => _p.setString('channel:$package', channel);

  /// Last versionCode the user was notified about, per package.
  int notifiedVersion(String package) => _p.getInt('notified:$package') ?? 0;
  Future<void> setNotified(String package, int vc) => _p.setInt('notified:$package', vc);

  int get checkHours => _p.getInt('check_hours') ?? 6;
  Future<void> setCheckHours(int h) => _p.setInt('check_hours', h);

  bool get biometricLock => _p.getBool('biometric_lock') ?? false;
  Future<void> setBiometricLock(bool v) => _p.setBool('biometric_lock', v);

  DateTime? get lastCheck {
    final ms = _p.getInt('last_check');
    return ms == null ? null : DateTime.fromMillisecondsSinceEpoch(ms);
  }

  Future<void> setLastCheck(DateTime t) => _p.setInt('last_check', t.millisecondsSinceEpoch);

  String? get storePubKey => _p.getString('store_pubkey');
  Future<void> setStorePubKey(String v) => _p.setString('store_pubkey', v);

  List<StoreApp> cachedCatalog() {
    final s = _p.getString('catalog');
    if (s == null) return [];
    try {
      return [for (final a in jsonDecode(s) as List) StoreApp.fromJson(a as Map<String, dynamic>)];
    } catch (_) {
      return [];
    }
  }

  Future<void> saveCatalog(List<StoreApp> apps) =>
      _p.setString('catalog', jsonEncode([for (final a in apps) a.toJson()]));

  Future<void> clear() => _p.clear();
}
