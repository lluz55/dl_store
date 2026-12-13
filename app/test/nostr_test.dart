// The app's Nostr code against vectors produced by go-nostr, the library the
// backend and dl_conn use (regenerate: go run ./tools/dartvectors).
import 'dart:convert';
import 'dart:io';

import 'package:dl_store/nostr/event.dart';
import 'package:dl_store/nostr/hex.dart';
import 'package:dl_store/nostr/keys.dart';
import 'package:dl_store/nostr/nip44.dart';
import 'package:dl_store/nostr/nip98.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  final v = jsonDecode(File('test/fixtures/nostr_vectors.json').readAsStringSync()) as Map<String, dynamic>;

  test('keys and bech32 match go-nostr', () {
    for (final k in v['Keys'] as List) {
      final keys = NostrKeys.parse(k['Nsec'] as String);
      expect(keys.secretHex, k['SK']);
      expect(keys.pubHex, k['Pub']);
      expect(keys.npub, k['Npub']);
      expect(keys.nsec, k['Nsec']);
      expect(pubHexFrom(k['Npub'] as String), k['Pub']);
      expect(NostrKeys.parse(k['SK'] as String).pubHex, k['Pub']);
    }
  });

  test('rejects malformed keys', () {
    for (final bad in [
      '',
      'nsec1abc',
      'npub1d3w4uucjfu7gy8qfsh0hsls3k0gp32r2m4thl2rxzcf6p4yamevs3jmrxg',
      '00' * 32,
      'zz' * 32,
    ]) {
      expect(() => NostrKeys.parse(bad), throwsFormatException, reason: bad);
    }
    // One flipped character breaks the checksum.
    final good = (v['Keys'] as List)[0]['Nsec'] as String;
    final flipped = '${good.substring(0, 10)}${good[10] == 'q' ? 'p' : 'q'}${good.substring(11)}';
    expect(() => NostrKeys.parse(flipped), throwsFormatException);
  });

  test('generated keys round-trip', () {
    final k = NostrKeys.generate();
    expect(NostrKeys.parse(k.nsec).pubHex, k.pubHex);
  });

  test('NIP-44 matches go-nostr byte for byte', () {
    for (final t in v['Nip44'] as List) {
      final ck = conversationKey(t['SK1'] as String, t['Pub2'] as String);
      expect(hexEncode(ck), t['ConversationKey']);
      final payload = nip44Encrypt(t['Plaintext'] as String, ck, nonce: hexDecode(t['Nonce'] as String));
      expect(payload, t['Payload']);
      expect(nip44Decrypt(t['Payload'] as String, ck), t['Plaintext']);
    }
  });

  test('NIP-44 is symmetric and rejects tampering', () {
    final keys = v['Keys'] as List;
    final a = keys[0], b = keys[1];
    final ab = conversationKey(a['SK'] as String, b['Pub'] as String);
    final ba = conversationKey(b['SK'] as String, a['Pub'] as String);
    expect(hexEncode(ab), hexEncode(ba));
    final p = nip44Encrypt('{"type":"release"}', ab);
    expect(nip44Decrypt(p, ba), '{"type":"release"}');
    final bytes = base64.decode(p);
    bytes[40] ^= 1;
    expect(() => nip44Decrypt(base64.encode(bytes), ba), throwsFormatException);
  });

  test('event id and signature match go-nostr', () {
    for (final e in v['Events'] as List) {
      final ev = NostrEvent(
        pubkey: e['Pub'] as String,
        createdAt: e['CreatedAt'] as int,
        kind: e['Kind'] as int,
        tags: [
          for (final t in e['Tags'] as List) [for (final s in t as List) s as String],
        ],
        content: e['Content'] as String,
        id: e['ID'] as String,
        sig: e['Sig'] as String,
      );
      expect(ev.serialize(), e['Serialized']);
      expect(ev.computeId(), e['ID']);
      expect(ev.verify(), isTrue);
    }
  });

  test('signed events verify and NIP-98 header carries the payload hash', () {
    final keys = NostrKeys.parse((v['Keys'] as List)[2]['SK'] as String);
    final hdr = nip98Auth(keys, 'post', 'https://x/store/api/admin/releases', body: utf8.encode('hello'));
    expect(hdr.startsWith('Nostr '), isTrue);
    final ev = NostrEvent.fromJson(jsonDecode(utf8.decode(base64.decode(hdr.substring(6)))) as Map<String, dynamic>);
    expect(ev.verify(), isTrue);
    expect(ev.kind, 27235);
    expect(ev.tag('method'), 'POST');
    expect(ev.tag('payload'), '2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824');
  });
}
