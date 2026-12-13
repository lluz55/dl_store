import 'dart:convert';

import 'package:http/http.dart' as http;

import '../config.dart';
import '../nostr/event.dart';
import '../nostr/keys.dart';
import '../nostr/nip44.dart';
import 'relays.dart';

class DlConnException implements Exception {
  DlConnException(this.message);
  final String message;
  @override
  String toString() => message;
}

/// First auth layer: dl_conn's Nostr handshake.
///
/// An encrypted discover_services DM to the host returns a one-time token;
/// POST /auth with X-Dl-Conn-Token redeems it for the dl_conn_session cookie.
/// The cookie is bound to the client address, so a network change means a
/// new login (the API client does that on its own).
class DlConnAuth {
  DlConnAuth(this.http_, {RelayPool? pool}) : pool = pool ?? RelayPool(StoreConfig.relays);

  final http.Client http_;
  final RelayPool pool;

  /// Returns the session cookie value.
  Future<String> login(NostrKeys keys) async {
    final token = await fetchToken(keys);
    final resp = await http_.post(Uri.parse('${StoreConfig.baseUrl}/auth'), headers: {'X-Dl-Conn-Token': token});
    if (resp.statusCode != 200) {
      throw DlConnException('dl_conn recusou o token (HTTP ${resp.statusCode})');
    }
    final cookie = _sessionCookie(resp.headers['set-cookie']);
    if (cookie == null) throw DlConnException('dl_conn não devolveu a sessão');
    return cookie;
  }

  static String? _sessionCookie(String? setCookie) {
    if (setCookie == null) return null;
    // package:http folds several Set-Cookie headers into one, comma separated.
    final m = RegExp(r'(?:^|[,\s])dl_conn_session=([^;,\s]+)').firstMatch(setCookie);
    return m?.group(1);
  }

  Future<String> fetchToken(NostrKeys keys) async {
    final host = pubHexFrom(StoreConfig.dlConnHostNpub);
    final ck = conversationKey(keys.secretHex, host);
    final req = NostrEvent.signed(
      keys,
      kind: 4,
      tags: [
        ['p', host],
      ],
      content: nip44Encrypt(jsonEncode({'action': 'discover_services'}), ck),
    );
    final since = req.createdAt - 10;
    final token = await pool.requestReply<String>(
      request: req,
      filter: {
        'kinds': [4],
        'authors': [host],
        '#p': [keys.pubHex],
        'since': since,
      },
      accept: (ev) {
        if (ev.pubkey != host || ev.createdAt < req.createdAt - 5) return null;
        try {
          final m = jsonDecode(nip44Decrypt(ev.content, ck)) as Map<String, dynamic>;
          final t = m['auth_token'] as String?;
          return (t == null || t.isEmpty) ? null : t;
        } catch (_) {
          return null;
        }
      },
    );
    if (token == null) {
      throw DlConnException(
        'O servidor não respondeu. Confira a internet; se persistir, esta chave ainda não foi autorizada no dl_conn.',
      );
    }
    return token;
  }
}
