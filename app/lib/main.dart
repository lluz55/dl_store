import 'package:local_auth/local_auth.dart';
import 'package:material_ui/material_ui.dart';

import 'data/prefs.dart';
import 'data/vault.dart';
import 'state.dart';
import 'ui/home.dart';
import 'ui/onboarding.dart';
import 'update/background.dart';
import 'update/notifications.dart';

final _nav = GlobalKey<NavigatorState>();

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  final state = AppState(SecureVault(), await Prefs.load());
  await Notifications.init(onTap: (pkg) => _installFromNotification(state, pkg));
  await BackgroundUpdates.init();
  state.pendingInstall = await Notifications.launchPackage();
  runApp(DlStoreApp(state));
  await state.start();
}

void _installFromNotification(AppState s, String package) {
  final u = s.updates.where((u) => u.app.package == package).firstOrNull;
  if (u != null) s.install(u.app, u.release);
}

class DlStoreApp extends StatefulWidget {
  const DlStoreApp(this.state, {super.key});
  final AppState state;

  @override
  State<DlStoreApp> createState() => _StoreAppState();
}

class _StoreAppState extends State<DlStoreApp> with WidgetsBindingObserver {
  bool _unlocked = false;

  AppState get s => widget.state;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    s.addListener(_onState);
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    s.removeListener(_onState);
    super.dispose();
  }

  void _onState() {
    // A notification tap that launched the app: install once the catalog is in.
    final p = s.pendingInstall;
    if (p != null && s.phase == Phase.ready && !s.refreshing && s.apps.isNotEmpty) {
      s.pendingInstall = null;
      _installFromNotification(s, p);
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState st) {
    if (s.phase != Phase.ready) return;
    if (st == AppLifecycleState.resumed) {
      s.prefs.reload().then((_) => s.refresh()); // also re-reads installed versions
    } else if (st == AppLifecycleState.paused) {
      s.pausePush();
      if (s.prefs.biometricLock) setState(() => _unlocked = false);
    }
  }

  Future<void> _unlock() async {
    try {
      final ok = await LocalAuthentication().authenticate(localizedReason: 'Desbloquear a dl_store');
      if (ok) setState(() => _unlocked = true);
    } catch (_) {
      setState(() => _unlocked = true); // no biometrics enrolled: don't lock the user out
    }
  }

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'dl_store',
      navigatorKey: _nav,
      theme: ThemeData(colorScheme: ColorScheme.fromSeed(seedColor: Colors.teal)),
      darkTheme: ThemeData(
        colorScheme: ColorScheme.fromSeed(seedColor: Colors.teal, brightness: Brightness.dark),
      ),
      home: ListenableBuilder(
        listenable: s,
        builder: (context, _) {
          switch (s.phase) {
            case Phase.loading:
              return const Scaffold(body: Center(child: CircularProgressIndicator()));
            case Phase.signedOut:
              return OnboardingPage(s);
            case Phase.ready:
              if (s.prefs.biometricLock && !_unlocked) {
                return Scaffold(
                  body: Center(
                    child: FilledButton.icon(
                      icon: const Icon(Icons.fingerprint),
                      label: const Text('Desbloquear'),
                      onPressed: _unlock,
                    ),
                  ),
                );
              }
              return HomePage(s);
          }
        },
      ),
    );
  }
}
