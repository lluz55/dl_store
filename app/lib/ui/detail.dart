import 'package:material_ui/material_ui.dart';

import '../data/models.dart';
import '../state.dart';
import 'auth_image.dart';
import 'home.dart';

class DetailPage extends StatelessWidget {
  const DetailPage(this.state, this.package, {super.key});
  final AppState state;
  final String package;

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable: state,
      builder: (context, _) {
        final app = state.apps.where((a) => a.package == package).firstOrNull;
        if (app == null) {
          return Scaffold(
            appBar: AppBar(),
            body: const Center(child: Text('App não encontrado')),
          );
        }
        return _Detail(state, app);
      },
    );
  }
}

class _Detail extends StatelessWidget {
  const _Detail(this.state, this.app);
  final AppState state;
  final StoreApp app;

  @override
  Widget build(BuildContext context) {
    final t = Theme.of(context).textTheme;
    final channel = state.prefs.channelOf(app.package);
    final act = AppAction.of(state, app);
    final busy = state.busy[app.package];
    final have = state.installed[app.package];
    final visible = app.releases.where((r) => channel == 'beta' || r.channel == 'stable').toList();

    return Scaffold(
      appBar: AppBar(title: Text(app.name)),
      body: ListView(
        padding: const EdgeInsets.all(16),
        children: [
          Row(
            children: [
              ClipRRect(borderRadius: BorderRadius.circular(16), child: AuthImage(state.api, app.iconPath, size: 72)),
              const SizedBox(width: 16),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(app.name, style: t.titleLarge),
                    Text(app.package, style: t.bodySmall),
                    if (have != null) Text('Instalado: versionCode $have', style: t.bodySmall),
                  ],
                ),
              ),
            ],
          ),
          const SizedBox(height: 16),
          if (busy != null) ...[
            Text(busy.label),
            const SizedBox(height: 4),
            LinearProgressIndicator(value: busy.progress),
          ] else if (act.open)
            OutlinedButton(onPressed: () => state.launch(app.package), child: const Text('Abrir'))
          else
            FilledButton(
              onPressed: act.release == null ? null : () => state.install(app, act.release!),
              child: Text(
                act.release == null
                    ? act.label
                    : '${act.label} ${act.release!.versionName} (${formatSize(act.release!.size)})',
              ),
            ),
          if (app.hasBeta) ...[
            const SizedBox(height: 12),
            SegmentedButton<String>(
              segments: const [
                ButtonSegment(value: 'stable', label: Text('Estável')),
                ButtonSegment(value: 'beta', label: Text('Beta')),
              ],
              selected: {channel},
              onSelectionChanged: (s) => state.setChannel(app.package, s.first),
            ),
          ],
          if (app.screenshots.isNotEmpty) ...[
            const SizedBox(height: 16),
            SizedBox(
              height: 360,
              child: ListView.separated(
                scrollDirection: Axis.horizontal,
                itemCount: app.screenshots.length,
                separatorBuilder: (_, _) => const SizedBox(width: 8),
                itemBuilder: (_, i) => ClipRRect(
                  borderRadius: BorderRadius.circular(12),
                  child: SizedBox(width: 200, child: AuthImage(state.api, app.screenshots[i], fit: BoxFit.cover)),
                ),
              ),
            ),
          ],
          if (app.description.isNotEmpty) ...[
            const SizedBox(height: 16),
            Text('Sobre', style: t.titleMedium),
            const SizedBox(height: 4),
            Text(app.description),
          ],
          const SizedBox(height: 16),
          Text('Novidades', style: t.titleMedium),
          for (final r in visible) _ReleaseTile(r, installed: have == r.versionCode),
        ],
      ),
    );
  }
}

class _ReleaseTile extends StatelessWidget {
  const _ReleaseTile(this.r, {required this.installed});
  final Release r;
  final bool installed;

  @override
  Widget build(BuildContext context) {
    final t = Theme.of(context).textTheme;
    final d = r.publishedAt.toLocal();
    final date = '${d.day.toString().padLeft(2, '0')}/${d.month.toString().padLeft(2, '0')}/${d.year}';
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 8),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Wrap(
            spacing: 8,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              Text(r.versionName, style: t.titleSmall),
              if (r.channel == 'beta') const Chip(label: Text('beta'), visualDensity: VisualDensity.compact),
              if (installed) const Chip(label: Text('instalada'), visualDensity: VisualDensity.compact),
              Text(date, style: t.bodySmall),
            ],
          ),
          if (r.changelog.isNotEmpty) Text(r.changelog),
        ],
      ),
    );
  }
}
