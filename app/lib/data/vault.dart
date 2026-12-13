import 'package:flutter_secure_storage/flutter_secure_storage.dart';

import '../nostr/keys.dart';

/// Secrets at rest: the nsec and the dl_conn session cookie.
///
/// flutter_secure_storage encrypts with a key held in the Android Keystore
/// (hardware-backed where the device has it); the values never touch
/// SharedPreferences in clear, logs or backups (allowBackup=false in the
/// manifest).
class SecureVault {
  SecureVault([FlutterSecureStorage? storage])
    : _s = storage ?? const FlutterSecureStorage(aOptions: AndroidOptions(resetOnError: true));

  final FlutterSecureStorage _s;

  static const _kNsec = 'nsec';
  static const _kSession = 'dl_conn_session';
  static const _kUser = 'user_name';

  NostrKeys? _cached;

  Future<NostrKeys?> keys() async {
    if (_cached != null) return _cached;
    final v = await _s.read(key: _kNsec);
    if (v == null || v.isEmpty) return null;
    try {
      return _cached = NostrKeys.parse(v);
    } on FormatException {
      return null;
    }
  }

  Future<void> saveKeys(NostrKeys keys) async {
    await _s.write(key: _kNsec, value: keys.nsec);
    _cached = keys;
  }

  Future<String?> session() => _s.read(key: _kSession);
  Future<void> saveSession(String? v) => v == null ? _s.delete(key: _kSession) : _s.write(key: _kSession, value: v);

  Future<String?> userName() => _s.read(key: _kUser);
  Future<void> saveUserName(String v) => _s.write(key: _kUser, value: v);

  /// "Sair": forgets everything secret.
  Future<void> wipe() async {
    _cached = null;
    await _s.deleteAll();
  }
}
