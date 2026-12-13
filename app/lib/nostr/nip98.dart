import 'dart:convert';
import 'dart:math';

import 'package:crypto/crypto.dart' as c;

import 'event.dart';
import 'hex.dart';
import 'keys.dart';

/// Header the store reads (dl_conn strips Authorization).
const nip98Header = 'X-Nostr-Auth';

/// Builds the X-Nostr-Auth value for [method] [url], committing to [body].
String nip98Auth(NostrKeys keys, String method, String url, {List<int>? body}) {
  final rnd = Random.secure();
  final tags = <List<String>>[
    ['u', url],
    ['method', method.toUpperCase()],
    // Distinguishes identical requests within the same second (replay check).
    ['nonce', hexEncode(List.generate(8, (_) => rnd.nextInt(256)))],
    if (body != null && body.isNotEmpty) ['payload', c.sha256.convert(body).toString()],
  ];
  final e = NostrEvent.signed(keys, kind: 27235, tags: tags);
  return 'Nostr ${base64.encode(utf8.encode(jsonEncode(e.toJson())))}';
}
