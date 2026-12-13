import 'package:dl_store/data/models.dart';
import 'package:dl_store/update/updater.dart';
import 'package:flutter_test/flutter_test.dart';

Release rel(int vc, String ch, {int minSdk = 26}) => Release(
  versionCode: vc,
  versionName: '1.$vc',
  channel: ch,
  changelog: '',
  sha256: 'x',
  size: 1,
  minSdk: minSdk,
  publishedAt: DateTime(2026),
  apkPath: '/a',
);

StoreApp app(String pkg, List<Release> rs) => StoreApp(
  package: pkg,
  name: pkg,
  summary: '',
  description: '',
  iconPath: null,
  screenshots: const [],
  releases: rs..sort((a, b) => b.versionCode.compareTo(a.versionCode)),
);

void main() {
  final a = app('com.a', [rel(3, 'stable'), rel(5, 'beta'), rel(4, 'stable')]);
  final b = app('com.b', [rel(2, 'stable')]);
  final c = app('com.c', [rel(9, 'stable', minSdk: 99)]);

  test('stable followers skip betas, beta followers get the newest of both', () {
    expect(a.latestFor('stable')!.versionCode, 4);
    expect(a.latestFor('beta')!.versionCode, 5);
    final onlyStableNewer = app('com.d', [rel(6, 'stable'), rel(5, 'beta')]);
    expect(onlyStableNewer.latestFor('beta')!.versionCode, 6);
  });

  test('only installed apps with something newer, respecting minSdk', () {
    final u = computeUpdates([a, b, c], {'com.a': 4, 'com.c': 1}, (_) => 'stable', sdk: 34);
    expect(u, isEmpty); // a is current on stable, b not installed, c needs SDK 99
    final ub = computeUpdates([a, b, c], {'com.a': 4}, (p) => p == 'com.a' ? 'beta' : 'stable', sdk: 34);
    expect(ub.single.release.versionCode, 5);
    final roundTrip = StoreApp.fromJson(a.toJson());
    expect(roundTrip.latestFor('beta')!.versionCode, 5);
  });
}
