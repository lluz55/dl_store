import 'dart:async';
import 'dart:convert';

import '../config.dart';
import '../net/relays.dart';
import '../nostr/keys.dart';
import '../nostr/nip44.dart';

/// Release notices pushed by the store over Nostr (NIP-44 DM from the
/// store's key). Only listened to while the app is open; the background
/// worker covers the rest.
class ReleasePush {
  ReleasePush(this.keys, this.storePubHex);

  final NostrKeys keys;
  final String storePubHex;
  RelaySubscription? _sub;
  StreamSubscription? _listen;

  void start(void Function(Map<String, dynamic> notice) onRelease) {
    stop();
    final ck = conversationKey(keys.secretHex, storePubHex);
    _sub = RelayPool(StoreConfig.relays).subscribe({
      'kinds': [4],
      'authors': [storePubHex],
      '#p': [keys.pubHex],
      'since': DateTime.now().millisecondsSinceEpoch ~/ 1000 - 60,
    });
    _listen = _sub!.events.listen((ev) {
      if (ev.pubkey != storePubHex) return;
      try {
        final m = jsonDecode(nip44Decrypt(ev.content, ck)) as Map<String, dynamic>;
        if (m['type'] == 'release') onRelease(m);
      } catch (_) {}
    });
  }

  void stop() {
    _listen?.cancel();
    _sub?.close();
    _listen = null;
    _sub = null;
  }
}
