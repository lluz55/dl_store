import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:crypto/crypto.dart' as c;
import 'package:http/http.dart' as http;

import '../config.dart';
import '../data/models.dart';
import '../data/vault.dart';
import '../nostr/keys.dart';
import '../nostr/nip98.dart';
import 'dlconn.dart';

class ApiException implements Exception {
  ApiException(this.status, this.message);
  final int status;
  final String message;

  /// The key is valid but not in the store's registry.
  bool get notRegistered => status == 403 && message.contains('not registered');

  @override
  String toString() => message;
}

/// Second auth layer + the store API. Every request carries the dl_conn
/// session cookie and a fresh NIP-98 event; when dl_conn rejects the session
/// (expired, or the phone changed networks) it logs in again once.
class StoreApi {
  StoreApi(this.vault, {http.Client? client, DlConnAuth? dlconn})
    : _http = client ?? http.Client(),
      _dlconnOverride = dlconn;

  final SecureVault vault;
  final http.Client _http;
  final DlConnAuth? _dlconnOverride;
  DlConnAuth get _dlconn => _dlconnOverride ?? DlConnAuth(_http);

  Future<NostrKeys> _keys() async {
    final k = await vault.keys();
    if (k == null) throw ApiException(0, 'Sem chave: entre com a sua nsec.');
    return k;
  }

  Future<String> _session(NostrKeys keys, {bool fresh = false}) async {
    if (!fresh) {
      final s = await vault.session();
      if (s != null) return s;
    }
    final s = await _dlconn.login(keys);
    await vault.saveSession(s);
    return s;
  }

  /// dl_conn's "no session" answer (403 with this text, or a redirect).
  static bool _dlconnRejected(http.BaseResponse r, String body) =>
      (r.statusCode == 403 && body.contains('authenticate at /auth')) ||
      (r.statusCode >= 300 && r.statusCode < 400) ||
      (r.statusCode == 401 && !(r.headers['content-type'] ?? '').contains('json'));

  Future<http.StreamedResponse> _send(String method, String path) async {
    final keys = await _keys();
    var session = await _session(keys);
    for (var attempt = 0; attempt < 2; attempt++) {
      final url = StoreConfig.storeUrl(path);
      final req = http.Request(method, Uri.parse(url))
        ..followRedirects = false
        ..headers.addAll({
          'Cookie': 'dl_conn_session=$session',
          nip98Header: nip98Auth(keys, method, url),
          'Accept': 'application/json',
        });
      final resp = await _http.send(req).timeout(const Duration(seconds: 60));
      if (resp.statusCode < 300) return resp;
      final body = await resp.stream.bytesToString();
      if (attempt == 0 && _dlconnRejected(resp, body)) {
        session = await _session(keys, fresh: true);
        continue;
      }
      throw ApiException(resp.statusCode, _errorText(resp.statusCode, body));
    }
    throw ApiException(0, 'unreachable');
  }

  static String _errorText(int status, String body) {
    try {
      final m = jsonDecode(body) as Map<String, dynamic>;
      if (m['error'] is String) return m['error'] as String;
    } catch (_) {}
    return 'HTTP $status';
  }

  Future<dynamic> _json(String path) async {
    final resp = await _send('GET', path);
    return jsonDecode(await resp.stream.bytesToString());
  }

  Future<Me> me() async => Me.fromJson(await _json('/api/me') as Map<String, dynamic>);

  Future<List<StoreApp>> catalog() async {
    final j = await _json('/api/catalog') as Map<String, dynamic>;
    return [for (final a in j['apps'] as List) StoreApp.fromJson(a as Map<String, dynamic>)];
  }

  Future<Uint8List> bytes(String path) async {
    final resp = await _send('GET', path);
    return Uint8List.fromList(await resp.stream.fold<List<int>>(<int>[], (a, b) => a..addAll(b)));
  }

  /// Downloads a release to [dest], checking size and sha256 while writing.
  /// The file is only left in place when the digest matches.
  Future<void> download(Release r, File dest, {void Function(double)? onProgress}) async {
    final resp = await _send('GET', r.apkPath);
    final tmp = File('${dest.path}.part');
    final sink = tmp.openWrite();
    final hasher = _Sha256Sink();
    var got = 0;
    try {
      await for (final chunk in resp.stream) {
        sink.add(chunk);
        hasher.add(chunk);
        got += chunk.length;
        if (r.size > 0) onProgress?.call(got / r.size);
      }
      await sink.flush();
    } finally {
      await sink.close();
    }
    final digest = hasher.close();
    if (digest != r.sha256 || (r.size > 0 && got != r.size)) {
      await tmp.delete().catchError((_) => tmp);
      throw ApiException(0, 'Download corrompido (sha256 não confere). Tente de novo.');
    }
    await tmp.rename(dest.path);
  }
}

class _Sha256Sink {
  final _out = _DigestHolder();
  late final ByteConversionSink _in = c.sha256.startChunkedConversion(_out);
  void add(List<int> b) => _in.add(b);
  String close() {
    _in.close();
    return _out.value.toString();
  }
}

class _DigestHolder implements Sink<c.Digest> {
  late c.Digest value;
  @override
  void add(c.Digest data) => value = data;
  @override
  void close() {}
}
