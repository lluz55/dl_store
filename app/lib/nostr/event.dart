import 'dart:convert';

import 'package:crypto/crypto.dart' as c;

import 'keys.dart';

/// A NIP-01 event.
class NostrEvent {
  NostrEvent({
    required this.pubkey,
    required this.createdAt,
    required this.kind,
    required this.tags,
    required this.content,
    this.id = '',
    this.sig = '',
  });

  final String pubkey;
  final int createdAt;
  final int kind;
  final List<List<String>> tags;
  final String content;
  String id;
  String sig;

  /// Creates and signs an event now.
  factory NostrEvent.signed(
    NostrKeys keys, {
    required int kind,
    List<List<String>> tags = const [],
    String content = '',
    int? createdAt,
  }) {
    final e = NostrEvent(
      pubkey: keys.pubHex,
      createdAt: createdAt ?? DateTime.now().millisecondsSinceEpoch ~/ 1000,
      kind: kind,
      tags: tags,
      content: content,
    );
    e.id = e.computeId();
    e.sig = keys.sign(e.id);
    return e;
  }

  factory NostrEvent.fromJson(Map<String, dynamic> j) => NostrEvent(
    id: j['id'] as String? ?? '',
    pubkey: j['pubkey'] as String? ?? '',
    createdAt: (j['created_at'] as num?)?.toInt() ?? 0,
    kind: (j['kind'] as num?)?.toInt() ?? -1,
    tags: [
      for (final t in (j['tags'] as List? ?? const [])) [for (final v in (t as List)) v.toString()],
    ],
    content: j['content'] as String? ?? '',
    sig: j['sig'] as String? ?? '',
  );

  /// NIP-01 serialization: [0, pubkey, created_at, kind, tags, content].
  String serialize() => jsonEncode([0, pubkey, createdAt, kind, tags, content]);

  String computeId() => c.sha256.convert(utf8.encode(serialize())).toString();

  /// True when the id matches the content and the signature is valid.
  bool verify() => id == computeId() && verifySchnorr(pubkey, id, sig);

  Map<String, dynamic> toJson() => {
    'id': id,
    'pubkey': pubkey,
    'created_at': createdAt,
    'kind': kind,
    'tags': tags,
    'content': content,
    'sig': sig,
  };

  String? tag(String name) {
    for (final t in tags) {
      if (t.length >= 2 && t[0] == name) return t[1];
    }
    return null;
  }
}
