// NIP-44 v2 encryption (secp256k1 ECDH + HKDF-SHA256 + ChaCha20 + HMAC-SHA256),
// as used by dl_conn's handshake and the store's release push.
// Spec: https://github.com/nostr-protocol/nips/blob/master/44.md
import 'dart:convert';
import 'dart:math';
import 'dart:typed_data';

import 'package:crypto/crypto.dart' as c;
import 'package:pointycastle/export.dart';

import 'hex.dart';

final ECDomainParameters _secp = ECDomainParameters('secp256k1');

Uint8List _hmac(List<int> key, List<int> msg) => Uint8List.fromList(c.Hmac(c.sha256, key).convert(msg).bytes);

/// Conversation key between our secret and their x-only public key.
Uint8List conversationKey(String secretHex, String peerPubHex) {
  final point = _secp.curve.decodePoint([0x02, ...hexDecode(peerPubHex)]);
  if (point == null) throw const FormatException('invalid public key');
  final shared = point * BigInt.parse(secretHex, radix: 16);
  if (shared == null || shared.isInfinity) throw const FormatException('invalid ECDH result');
  final sharedX = bigIntToBytes32(shared.x!.toBigInteger()!);
  return _hmac(utf8.encode('nip44-v2'), sharedX); // HKDF-extract
}

({Uint8List chachaKey, Uint8List chachaNonce, Uint8List hmacKey}) _messageKeys(
  Uint8List conversationKey,
  Uint8List nonce,
) {
  // HKDF-expand(PRK = conversation key, info = nonce, L = 76)
  final out = BytesBuilder();
  var t = Uint8List(0);
  for (var i = 1; out.length < 76; i++) {
    t = _hmac(conversationKey, [...t, ...nonce, i]);
    out.add(t);
  }
  final k = out.toBytes();
  return (chachaKey: k.sublist(0, 32), chachaNonce: k.sublist(32, 44), hmacKey: k.sublist(44, 76));
}

int _paddedLen(int len) {
  if (len <= 32) return 32;
  final nextPower = 1 << ((len - 1).bitLength);
  final chunk = nextPower <= 256 ? 32 : nextPower ~/ 8;
  return chunk * (((len - 1) ~/ chunk) + 1);
}

Uint8List _chacha(Uint8List key, Uint8List nonce, Uint8List data) {
  final engine = ChaCha7539Engine()..init(true, ParametersWithIV(KeyParameter(key), nonce));
  return engine.process(data);
}

/// Encrypts [plaintext]. [nonce] is for tests only (32 random bytes otherwise).
String nip44Encrypt(String plaintext, Uint8List conversationKey, {Uint8List? nonce}) {
  final pt = utf8.encode(plaintext);
  if (pt.isEmpty || pt.length > 65535) throw const FormatException('plaintext size');
  final n = nonce ?? Uint8List.fromList(List.generate(32, (_) => Random.secure().nextInt(256)));
  final keys = _messageKeys(conversationKey, n);
  final padded = Uint8List(2 + _paddedLen(pt.length))
    ..[0] = pt.length >> 8
    ..[1] = pt.length & 0xff
    ..setRange(2, 2 + pt.length, pt);
  final ct = _chacha(keys.chachaKey, keys.chachaNonce, padded);
  final mac = _hmac(keys.hmacKey, [...n, ...ct]);
  return base64.encode([2, ...n, ...ct, ...mac]);
}

/// Decrypts a NIP-44 v2 payload. Throws [FormatException] on any failure.
String nip44Decrypt(String payload, Uint8List conversationKey) {
  if (payload.isEmpty || payload[0] == '#') throw const FormatException('unknown version');
  if (payload.length < 132 || payload.length > 87472) throw const FormatException('payload size');
  final data = base64.decode(payload);
  if (data.length < 99 || data.length > 65603 || data[0] != 2) {
    throw const FormatException('bad payload');
  }
  final n = Uint8List.fromList(data.sublist(1, 33));
  final ct = Uint8List.fromList(data.sublist(33, data.length - 32));
  final mac = data.sublist(data.length - 32);
  final keys = _messageKeys(conversationKey, n);
  final want = _hmac(keys.hmacKey, [...n, ...ct]);
  var diff = 0;
  for (var i = 0; i < 32; i++) {
    diff |= want[i] ^ mac[i];
  }
  if (diff != 0) throw const FormatException('invalid MAC');
  final padded = _chacha(keys.chachaKey, keys.chachaNonce, ct);
  final len = (padded[0] << 8) | padded[1];
  if (len == 0 || padded.length != 2 + _paddedLen(len)) throw const FormatException('bad padding');
  return utf8.decode(padded.sublist(2, 2 + len));
}
