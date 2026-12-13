import 'package:flutter_local_notifications/flutter_local_notifications.dart';

import 'updater.dart';

/// Payload of an update notification: `install:<package>`.
typedef NotificationTap = void Function(String package);

class Notifications {
  static final _plugin = FlutterLocalNotificationsPlugin();
  static bool _ready = false;

  static const _channel = AndroidNotificationDetails(
    'updates',
    'Atualizações',
    channelDescription: 'Novas versões dos seus apps',
    importance: Importance.defaultImportance,
    priority: Priority.defaultPriority,
  );

  static Future<void> init({NotificationTap? onTap}) async {
    await _plugin.initialize(
      settings: const InitializationSettings(android: AndroidInitializationSettings('@mipmap/ic_launcher')),
      onDidReceiveNotificationResponse: (r) {
        final p = r.payload ?? '';
        if (p.startsWith('install:')) onTap?.call(p.substring(8));
      },
    );
    _ready = true;
  }

  /// The package of the notification that launched the app, if any.
  static Future<String?> launchPackage() async {
    final d = await _plugin.getNotificationAppLaunchDetails();
    final p = d?.notificationResponse?.payload ?? '';
    return (d?.didNotificationLaunchApp ?? false) && p.startsWith('install:') ? p.substring(8) : null;
  }

  static Future<void> requestPermission() async {
    await _plugin
        .resolvePlatformSpecificImplementation<AndroidFlutterLocalNotificationsPlugin>()
        ?.requestNotificationsPermission();
  }

  static Future<void> updateReady(UpdateInfo u) async {
    if (!_ready) await init();
    await _plugin.show(
      id: u.app.package.hashCode & 0x7fffffff,
      title: '${u.app.name} ${u.release.versionName}',
      body: 'Atualização pronta. Toque para instalar.',
      notificationDetails: const NotificationDetails(android: _channel),
      payload: 'install:${u.app.package}',
    );
  }

  static Future<void> cancel(String package) => _plugin.cancel(id: package.hashCode & 0x7fffffff);
}
