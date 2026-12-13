import 'dart:async';
import 'dart:convert';
import 'dart:math';

import 'package:web_socket_channel/web_socket_channel.dart';

import '../nostr/event.dart';

/// Minimal multi-relay client: one-shot request/reply and long-lived
/// subscriptions. Every incoming event is signature-checked; relays are
/// untrusted.
class RelayPool {
  RelayPool(this.urls);

  final List<String> urls;

  static String _subId() => 'dls${Random.secure().nextInt(1 << 30)}';

  /// Subscribes with [filter], publishes [request] once subscribed, and
  /// returns the first event [accept] takes, or null on [timeout].
  Future<T?> requestReply<T>({
    required NostrEvent request,
    required Map<String, dynamic> filter,
    required T? Function(NostrEvent) accept,
    Duration timeout = const Duration(seconds: 45),
  }) async {
    final done = Completer<T?>();
    final channels = <WebSocketChannel>[];
    final sub = _subId();
    var failed = 0;

    void finish(T? v) {
      if (!done.isCompleted) done.complete(v);
    }

    for (final url in urls) {
      () async {
        WebSocketChannel? ch;
        try {
          ch = WebSocketChannel.connect(Uri.parse(url));
          channels.add(ch);
          await ch.ready.timeout(const Duration(seconds: 10));
          ch.stream.listen(
            (raw) {
              final ev = _parseEvent(raw, sub);
              if (ev == null) return;
              final v = accept(ev);
              if (v != null) finish(v);
            },
            onError: (_) {},
            cancelOnError: true,
          );
          ch.sink.add(jsonEncode(['REQ', sub, filter]));
          // Subscribed first so a fast answer is not missed.
          await Future<void>.delayed(const Duration(milliseconds: 1500));
          ch.sink.add(jsonEncode(['EVENT', request.toJson()]));
        } catch (_) {
          failed++;
          if (failed == urls.length) finish(null);
        }
      }();
    }

    final timer = Timer(timeout, () => finish(null));
    try {
      return await done.future;
    } finally {
      timer.cancel();
      for (final ch in channels) {
        try {
          ch.sink.add(jsonEncode(['CLOSE', sub]));
          await ch.sink.close();
        } catch (_) {}
      }
    }
  }

  /// Long-lived subscription across all relays, reconnecting with backoff.
  /// Duplicate events (same id from several relays) are delivered once.
  RelaySubscription subscribe(Map<String, dynamic> filter) => RelaySubscription._(urls, filter);

  static NostrEvent? _parseEvent(dynamic raw, String sub) {
    try {
      final msg = jsonDecode(raw as String);
      if (msg is! List || msg.length < 3 || msg[0] != 'EVENT' || msg[1] != sub) return null;
      final ev = NostrEvent.fromJson(msg[2] as Map<String, dynamic>);
      return ev.verify() ? ev : null;
    } catch (_) {
      return null;
    }
  }
}

class RelaySubscription {
  RelaySubscription._(List<String> urls, this._filter) {
    for (final u in urls) {
      _run(u);
    }
  }

  final Map<String, dynamic> _filter;
  final _out = StreamController<NostrEvent>.broadcast();
  final _seen = <String>{};
  final _channels = <WebSocketChannel>[];
  bool _closed = false;

  Stream<NostrEvent> get events => _out.stream;

  Future<void> _run(String url) async {
    var backoff = 2;
    while (!_closed) {
      final sub = RelayPool._subId();
      final ended = Completer<void>();
      try {
        final ch = WebSocketChannel.connect(Uri.parse(url));
        _channels.add(ch);
        await ch.ready.timeout(const Duration(seconds: 10));
        backoff = 2;
        ch.stream.listen(
          (raw) {
            final ev = RelayPool._parseEvent(raw, sub);
            if (ev != null && _seen.add(ev.id) && !_out.isClosed) _out.add(ev);
          },
          onDone: () => ended.complete(),
          onError: (_) {
            if (!ended.isCompleted) ended.complete();
          },
        );
        ch.sink.add(jsonEncode(['REQ', sub, _filter]));
        await ended.future;
        _channels.remove(ch);
      } catch (_) {}
      if (_closed) break;
      await Future<void>.delayed(Duration(seconds: backoff));
      backoff = min(backoff * 2, 120);
    }
  }

  Future<void> close() async {
    _closed = true;
    for (final ch in List.of(_channels)) {
      try {
        await ch.sink.close();
      } catch (_) {}
    }
    await _out.close();
  }
}
