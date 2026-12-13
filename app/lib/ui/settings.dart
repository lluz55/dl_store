import 'package:dl_installer/dl_installer.dart';
import 'package:flutter/services.dart';
import 'package:local_auth/local_auth.dart';
import 'package:material_ui/material_ui.dart';

import '../state.dart';
import '../update/background.dart';

class SettingsPage extends StatefulWidget {
  const SettingsPage(this.state, {super.key});
  final AppState state;

  @override
  State<SettingsPage> createState() => _SettingsPageState();
}

class _SettingsPageState extends State<SettingsPage> {
  String? _npub;
  String? _version;

  @override
  void initState() {
    super.initState();
    widget.state.vault.keys().then((k) => setState(() => _npub = k?.npub));
    PlatformInstaller.instance.selfVersion().then((v) => mounted ? setState(() => _version = v) : null);
  }

  Future<void> _toggleBiometric(bool v) async {
    if (v) {
      final ok = await LocalAuthentication().authenticate(localizedReason: 'Confirme para ativar o bloqueio');
      if (!ok) return;
    }
    await widget.state.prefs.setBiometricLock(v);
    setState(() {});
  }

  Future<void> _setHours(int h) async {
    await widget.state.prefs.setCheckHours(h);
    await BackgroundUpdates.schedule(h);
    setState(() {});
  }

  Future<void> _signOut() async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (c) => AlertDialog(
        title: const Text('Sair?'),
        content: const Text('A nsec será apagada deste aparelho. Para entrar de novo você vai precisar dela.'),
        actions: [
          TextButton(onPressed: () => Navigator.pop(c, false), child: const Text('Cancelar')),
          FilledButton(onPressed: () => Navigator.pop(c, true), child: const Text('Sair')),
        ],
      ),
    );
    if (ok != true) return;
    await widget.state.signOut();
    if (mounted) Navigator.of(context).popUntil((r) => r.isFirst);
  }

  @override
  Widget build(BuildContext context) {
    final s = widget.state;
    final last = s.prefs.lastCheck;
    return Scaffold(
      appBar: AppBar(title: const Text('Configurações')),
      body: ListView(
        children: [
          ListTile(
            leading: const Icon(Icons.person),
            title: Text(s.me?.name ?? '…'),
            subtitle: Text(_npub ?? '', maxLines: 1, overflow: TextOverflow.ellipsis),
            trailing: IconButton(
              icon: const Icon(Icons.copy),
              tooltip: 'Copiar npub',
              onPressed: _npub == null ? null : () => Clipboard.setData(ClipboardData(text: _npub!)),
            ),
          ),
          const Divider(),
          ListTile(
            leading: const Icon(Icons.schedule),
            title: const Text('Procurar atualizações a cada'),
            subtitle: Text(last == null ? 'Nunca verificado' : 'Última: ${last.toLocal()}'.split('.').first),
            trailing: DropdownButton<int>(
              value: s.prefs.checkHours,
              items: const [1, 3, 6, 12, 24].map((h) => DropdownMenuItem(value: h, child: Text('$h h'))).toList(),
              onChanged: (h) => h == null ? null : _setHours(h),
            ),
          ),
          SwitchListTile(
            secondary: const Icon(Icons.fingerprint),
            title: const Text('Pedir biometria ao abrir'),
            value: s.prefs.biometricLock,
            onChanged: _toggleBiometric,
          ),
          ListTile(
            leading: const Icon(Icons.info_outline),
            title: const Text('Versão do app'),
            subtitle: Text(_version ?? '…'),
          ),
          const Divider(),
          ListTile(
            leading: Icon(Icons.logout, color: Theme.of(context).colorScheme.error),
            title: const Text('Sair e apagar a chave deste aparelho'),
            onTap: _signOut,
          ),
        ],
      ),
    );
  }
}
