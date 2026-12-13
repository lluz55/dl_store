import 'package:material_ui/material_ui.dart';

import '../data/models.dart';
import '../state.dart';
import 'auth_image.dart';
import 'detail.dart';
import 'settings.dart';

String formatSize(int bytes) =>
    bytes >= 1 << 20 ? '${(bytes / (1 << 20)).toStringAsFixed(1)} MB' : '${(bytes / 1024).ceil()} KB';

class HomePage extends StatelessWidget {
  const HomePage(this.state, {super.key});
  final AppState state;

  @override
  Widget build(BuildContext context) {
    final updates = state.updates;
    return Scaffold(
      appBar: AppBar(
        title: const Text('dl_store'),
        actions: [
          if (state.refreshing)
            const Padding(
              padding: EdgeInsets.all(16),
              child: SizedBox.square(dimension: 20, child: CircularProgressIndicator(strokeWidth: 2)),
            ),
          IconButton(
            tooltip: 'Configurações',
            icon: const Icon(Icons.settings),
            onPressed: () => Navigator.push(context, MaterialPageRoute(builder: (_) => SettingsPage(state))),
          ),
        ],
      ),
      body: RefreshIndicator(
        onRefresh: state.refresh,
        child: ListView(
          children: [
            if (!state.canInstall)
              _Banner(
                icon: Icons.security,
                text: 'Permita que a dl_store instale apps para poder atualizar.',
                action: 'Permitir',
                onTap: state.openInstallSettings,
              ),
            if (state.error != null) _Banner(icon: Icons.error_outline, text: state.error!, error: true),
            if (updates.isNotEmpty)
              ListTile(
                title: Text(
                  '${updates.length} atualização${updates.length > 1 ? 'ões' : ''} disponível${updates.length > 1 ? 'is' : ''}',
                ),
                trailing: FilledButton(onPressed: state.installAllUpdates, child: const Text('Atualizar tudo')),
              ),
            if (state.apps.isEmpty && !state.refreshing)
              const Padding(
                padding: EdgeInsets.all(32),
                child: Text('Nenhum app disponível para você ainda.', textAlign: TextAlign.center),
              ),
            for (final a in state.apps) _AppTile(state, a),
          ],
        ),
      ),
    );
  }
}

class _Banner extends StatelessWidget {
  const _Banner({required this.icon, required this.text, this.action, this.onTap, this.error = false});
  final IconData icon;
  final String text;
  final String? action;
  final VoidCallback? onTap;
  final bool error;

  @override
  Widget build(BuildContext context) {
    final cs = Theme.of(context).colorScheme;
    return Card(
      margin: const EdgeInsets.fromLTRB(12, 8, 12, 0),
      color: error ? cs.errorContainer : cs.secondaryContainer,
      child: ListTile(
        leading: Icon(icon),
        title: Text(text),
        trailing: action == null ? null : TextButton(onPressed: onTap, child: Text(action!)),
      ),
    );
  }
}

/// What the main button of an app does right now.
class AppAction {
  AppAction(this.label, this.release, {this.open = false});
  final String label;
  final Release? release;
  final bool open;

  static AppAction of(AppState s, StoreApp a) {
    final have = s.installed[a.package];
    final latest = a.latestFor(s.prefs.channelOf(a.package), sdk: s.sdk);
    if (latest == null) return AppAction('Indisponível', null);
    if (have == null) return AppAction('Instalar', latest);
    if (latest.versionCode > have) return AppAction('Atualizar', latest);
    return AppAction('Abrir', null, open: true);
  }
}

class _AppTile extends StatelessWidget {
  const _AppTile(this.state, this.app);
  final AppState state;
  final StoreApp app;

  @override
  Widget build(BuildContext context) {
    final busy = state.busy[app.package];
    final act = AppAction.of(state, app);
    final latest = app.latestFor(state.prefs.channelOf(app.package), sdk: state.sdk);
    final sub = [
      if (latest != null) latest.versionName,
      if (latest?.channel == 'beta') 'beta',
      if (app.summary.isNotEmpty) app.summary,
    ].join(' · ');
    return ListTile(
      leading: ClipRRect(borderRadius: BorderRadius.circular(10), child: AuthImage(state.api, app.iconPath, size: 48)),
      title: Text(app.name),
      subtitle: busy != null
          ? LinearProgressIndicator(value: busy.progress)
          : Text(sub, maxLines: 2, overflow: TextOverflow.ellipsis),
      trailing: busy != null
          ? Text(busy.label, style: Theme.of(context).textTheme.labelSmall)
          : _ActionButton(state, app, act),
      onTap: () => Navigator.push(context, MaterialPageRoute(builder: (_) => DetailPage(state, app.package))),
    );
  }
}

class _ActionButton extends StatelessWidget {
  const _ActionButton(this.state, this.app, this.act);
  final AppState state;
  final StoreApp app;
  final AppAction act;

  @override
  Widget build(BuildContext context) {
    if (act.open) {
      return OutlinedButton(onPressed: () => state.launch(app.package), child: Text(act.label));
    }
    final r = act.release;
    return FilledButton.tonal(onPressed: r == null ? null : () => state.install(app, r), child: Text(act.label));
  }
}
