import 'dart:async';

import 'package:flutter/services.dart';

class InstallStatus {
  InstallStatus(this.package, this.status, this.message);
  final String package;
  final String status; // pending | success | failure | aborted
  final String? message;
}

/// Bridge to MainActivity/Installer.kt (PackageInstaller + PackageManager).
class PlatformInstaller {
  PlatformInstaller._() {
    _ch.setMethodCallHandler((call) async {
      if (call.method == 'installStatus') {
        final m = Map<String, dynamic>.from(call.arguments as Map);
        _status.add(InstallStatus(m['package'] as String, m['status'] as String, m['message'] as String?));
      }
    });
  }
  static final instance = PlatformInstaller._();

  static const _ch = MethodChannel('dl_store/installer');
  final _status = StreamController<InstallStatus>.broadcast();

  Stream<InstallStatus> get statuses => _status.stream;

  /// package → installed versionCode, for the packages that are installed.
  Future<Map<String, int>> installedVersions(List<String> packages) async {
    final m = await _ch.invokeMapMethod<String, dynamic>('installedVersions', packages) ?? {};
    return m.map((k, v) => MapEntry(k, (v as num).toInt()));
  }

  /// This app's own "versionName (versionCode)".
  Future<String> selfVersion() async => await _ch.invokeMethod<String>('selfVersion') ?? '';
  Future<int> sdkInt() async => await _ch.invokeMethod<int>('sdkInt') ?? 0;
  Future<bool> canInstall() async => await _ch.invokeMethod<bool>('canInstall') ?? false;
  Future<void> openInstallSettings() => _ch.invokeMethod('openInstallSettings');
  Future<void> install(String path, String package) => _ch.invokeMethod('install', {'path': path, 'package': package});
  Future<bool> launch(String package) async => await _ch.invokeMethod<bool>('launch', package) ?? false;
}
