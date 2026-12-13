// Bech32 (BIP-173) as used by NIP-19 for npub/nsec. Only the 32-byte key
// forms are needed here.
import 'dart:typed_data';

const _charset = 'qpzry9x8gf2tvdw0s3jn54khce6mua7l';
const _gen = [0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3];

int _polymod(List<int> values) {
  var chk = 1;
  for (final v in values) {
    final top = chk >> 25;
    chk = ((chk & 0x1ffffff) << 5) ^ v;
    for (var i = 0; i < 5; i++) {
      if ((top >> i) & 1 == 1) chk ^= _gen[i];
    }
  }
  return chk;
}

List<int> _hrpExpand(String hrp) => [...hrp.codeUnits.map((c) => c >> 5), 0, ...hrp.codeUnits.map((c) => c & 31)];

List<int> _convertBits(List<int> data, int from, int to, {required bool pad}) {
  var acc = 0, bits = 0;
  final out = <int>[];
  final maxv = (1 << to) - 1;
  for (final value in data) {
    if (value < 0 || (value >> from) != 0) throw const FormatException('bad bech32 data');
    acc = (acc << from) | value;
    bits += from;
    while (bits >= to) {
      bits -= to;
      out.add((acc >> bits) & maxv);
    }
  }
  if (pad) {
    if (bits > 0) out.add((acc << (to - bits)) & maxv);
  } else if (bits >= from || ((acc << (to - bits)) & maxv) != 0) {
    throw const FormatException('bad bech32 padding');
  }
  return out;
}

String bech32Encode(String hrp, Uint8List data) {
  final values = _convertBits(data, 8, 5, pad: true);
  final poly = _polymod([..._hrpExpand(hrp), ...values, 0, 0, 0, 0, 0, 0]) ^ 1;
  final checksum = List.generate(6, (i) => (poly >> (5 * (5 - i))) & 31);
  return '${hrp}1${[...values, ...checksum].map((v) => _charset[v]).join()}';
}

/// Returns (hrp, bytes). Throws [FormatException] on any error.
(String, Uint8List) bech32Decode(String input) {
  final s = input.trim();
  if (s.toLowerCase() != s && s.toUpperCase() != s) {
    throw const FormatException('mixed case');
  }
  final lower = s.toLowerCase();
  final pos = lower.lastIndexOf('1');
  if (pos < 1 || pos + 7 > lower.length || lower.length > 120) {
    throw const FormatException('bad bech32 length');
  }
  final hrp = lower.substring(0, pos);
  final values = <int>[];
  for (final c in lower.substring(pos + 1).split('')) {
    final v = _charset.indexOf(c);
    if (v < 0) throw const FormatException('bad bech32 character');
    values.add(v);
  }
  if (_polymod([..._hrpExpand(hrp), ...values]) != 1) {
    throw const FormatException('bad bech32 checksum');
  }
  final bytes = _convertBits(values.sublist(0, values.length - 6), 5, 8, pad: false);
  return (hrp, Uint8List.fromList(bytes));
}
