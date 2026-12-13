import 'package:flutter/widgets.dart';
import 'package:workmanager/workmanager.dart';

import '../data/prefs.dart';
import '../data/vault.dart';
import '../net/api.dart';
import 'notifications.dart';
import 'updater.dart';

const _task = 'dl_store.check';

/// WorkManager entry point (runs in a background isolate).
@pragma('vm:entry-point')
void backgroundDispatcher() {
  Workmanager().executeTask((task, input) async {
    WidgetsFlutterBinding.ensureInitialized();
    try {
      final vault = SecureVault();
      if (await vault.keys() == null) return true; // signed out
      await Notifications.init();
      await Updater(StoreApi(vault), await Prefs.load()).check();
      return true;
    } catch (_) {
      return false; // WorkManager retries with backoff
    }
  });
}

class BackgroundUpdates {
  static Future<void> init() => Workmanager().initialize(backgroundDispatcher);

  /// (Re)schedules the periodic check. Android's floor is 15 minutes.
  static Future<void> schedule(int hours) => Workmanager().registerPeriodicTask(
    _task,
    _task,
    frequency: Duration(hours: hours),
    flexInterval: const Duration(minutes: 30),
    constraints: Constraints(networkType: NetworkType.connected),
    existingWorkPolicy: ExistingPeriodicWorkPolicy.update,
    backoffPolicy: BackoffPolicy.exponential,
    backoffPolicyDelay: const Duration(minutes: 10),
  );

  static Future<void> cancel() => Workmanager().cancelByUniqueName(_task);
}
