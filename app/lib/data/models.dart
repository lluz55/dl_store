class Release {
  Release({
    required this.versionCode,
    required this.versionName,
    required this.channel,
    required this.changelog,
    required this.sha256,
    required this.size,
    required this.minSdk,
    required this.publishedAt,
    required this.apkPath,
  });

  final int versionCode;
  final String versionName;
  final String channel;
  final String changelog;
  final String sha256;
  final int size;
  final int minSdk;
  final DateTime publishedAt;
  final String apkPath;

  factory Release.fromJson(Map<String, dynamic> j) => Release(
    versionCode: (j['version_code'] as num).toInt(),
    versionName: j['version_name'] as String? ?? '',
    channel: j['channel'] as String? ?? 'stable',
    changelog: j['changelog'] as String? ?? '',
    sha256: j['sha256'] as String? ?? '',
    size: (j['size'] as num?)?.toInt() ?? 0,
    minSdk: (j['min_sdk'] as num?)?.toInt() ?? 0,
    publishedAt: DateTime.tryParse(j['published_at'] as String? ?? '') ?? DateTime(2000),
    apkPath: j['apk_path'] as String,
  );

  Map<String, dynamic> toJson() => {
    'version_code': versionCode,
    'version_name': versionName,
    'channel': channel,
    'changelog': changelog,
    'sha256': sha256,
    'size': size,
    'min_sdk': minSdk,
    'published_at': publishedAt.toIso8601String(),
    'apk_path': apkPath,
  };
}

class StoreApp {
  StoreApp({
    required this.package,
    required this.name,
    required this.summary,
    required this.description,
    required this.iconPath,
    required this.screenshots,
    required this.releases,
  });

  final String package;
  final String name;
  final String summary;
  final String description;
  final String? iconPath;
  final List<String> screenshots;
  final List<Release> releases; // newest versionCode first

  bool get hasBeta => releases.any((r) => r.channel == 'beta');

  /// The newest release for someone following [channel]: beta followers
  /// also get stable releases newer than the last beta.
  Release? latestFor(String channel, {int sdk = 1 << 30}) {
    for (final r in releases) {
      if (r.minSdk > sdk) continue;
      if (r.channel == 'stable' || (channel == 'beta' && r.channel == 'beta')) return r;
    }
    return null;
  }

  factory StoreApp.fromJson(Map<String, dynamic> j) => StoreApp(
    package: j['package'] as String,
    name: j['name'] as String? ?? j['package'] as String,
    summary: j['summary'] as String? ?? '',
    description: j['description'] as String? ?? '',
    iconPath: j['icon_path'] as String?,
    screenshots: [for (final s in (j['screenshot_paths'] as List? ?? const [])) s as String],
    releases: [for (final r in (j['releases'] as List? ?? const [])) Release.fromJson(r as Map<String, dynamic>)]
      ..sort((a, b) => b.versionCode.compareTo(a.versionCode)),
  );

  Map<String, dynamic> toJson() => {
    'package': package,
    'name': name,
    'summary': summary,
    'description': description,
    'icon_path': iconPath,
    'screenshot_paths': screenshots,
    'releases': [for (final r in releases) r.toJson()],
  };
}

class Me {
  Me({required this.name, required this.npub, required this.publisher, required this.storePubKey});
  final String name;
  final String npub;
  final bool publisher;
  final String storePubKey;

  factory Me.fromJson(Map<String, dynamic> j) => Me(
    name: j['name'] as String,
    npub: j['npub'] as String? ?? '',
    publisher: j['publisher'] as bool? ?? false,
    storePubKey: j['store_pubkey'] as String? ?? '',
  );
}
