import 'dart:math';
import 'dart:typed_data';

import 'package:bip340/bip340.dart' as bip340;

import 'bech32.dart';
import 'hex.dart';

/// secp256k1 group order.
final BigInt _n = BigInt.parse('fffffffffffffffffffffffffffffffebaaedce6af48a03bbfd25e8cd0364141', radix: 16);

/// A Nostr identity. The secret lives only in memory here; persistence is
/// [SecureVault]'s job.
class NostrKeys {
  NostrKeys._(this.secretHex, this.pubHex);

  final String secretHex;
  final String pubHex;

  /// From an nsec1… or 64-char hex secret. Throws [FormatException].
  factory NostrKeys.parse(String input) {
    final v = input.trim();
    String sk;
    if (v.startsWith('nsec')) {
      final (hrp, data) = bech32Decode(v);
      if (hrp != 'nsec' || data.length != 32) {
        throw const FormatException('nsec inválida');
      }
      sk = hexEncode(data);
    } else if (RegExp(r'^[0-9a-fA-F]{64}$').hasMatch(v)) {
      sk = v.toLowerCase();
    } else {
      throw const FormatException('Isso não parece uma nsec (nsec1…)');
    }
    final d = BigInt.parse(sk, radix: 16);
    if (d == BigInt.zero || d >= _n) throw const FormatException('nsec fora do intervalo válido');
    return NostrKeys._(sk, bip340.getPublicKey(sk).toLowerCase());
  }

  /// A fresh random key.
  factory NostrKeys.generate() {
    final rnd = Random.secure();
    while (true) {
      final b = Uint8List.fromList(List.generate(32, (_) => rnd.nextInt(256)));
      final d = BigInt.parse(hexEncode(b), radix: 16);
      if (d > BigInt.zero && d < _n) return NostrKeys.parse(hexEncode(b));
    }
  }

  String get nsec => bech32Encode('nsec', hexDecode(secretHex));
  String get npub => npubFromHex(pubHex);

  /// BIP-340 signature of a 32-byte message (hex).
  String sign(String messageHex) {
    final rnd = Random.secure();
    final aux = hexEncode(Uint8List.fromList(List.generate(32, (_) => rnd.nextInt(256))));
    return bip340.sign(secretHex, messageHex, aux).toLowerCase();
  }
}

String npubFromHex(String pubHex) => bech32Encode('npub', hexDecode(pubHex));

/// npub1… or hex → hex. Throws [FormatException].
String pubHexFrom(String input) {
  final v = input.trim();
  if (v.startsWith('npub')) {
    final (hrp, data) = bech32Decode(v);
    if (hrp != 'npub' || data.length != 32) throw const FormatException('npub inválida');
    return hexEncode(data);
  }
  if (RegExp(r'^[0-9a-fA-F]{64}$').hasMatch(v)) return v.toLowerCase();
  throw const FormatException('npub inválida');
}

bool verifySchnorr(String pubHex, String messageHex, String sigHex) {
  try {
    return bip340.verify(pubHex, messageHex, sigHex);
  } catch (_) {
    return false;
  }
}
