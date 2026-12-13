import 'dart:typed_data';

import 'package:material_ui/material_ui.dart';

import '../net/api.dart';

/// Image behind the store's auth (icons, screenshots), cached in memory.
class AuthImage extends StatefulWidget {
  const AuthImage(this.api, this.path, {super.key, this.size, this.fit = BoxFit.cover, this.placeholder});

  final StoreApi api;
  final String? path;
  final double? size;
  final BoxFit fit;
  final Widget? placeholder;

  static final _cache = <String, Uint8List>{};

  @override
  State<AuthImage> createState() => _AuthImageState();
}

class _AuthImageState extends State<AuthImage> {
  Uint8List? _bytes;

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void didUpdateWidget(AuthImage old) {
    super.didUpdateWidget(old);
    if (old.path != widget.path) _load();
  }

  Future<void> _load() async {
    final p = widget.path;
    if (p == null) return;
    final cached = AuthImage._cache[p];
    if (cached != null) {
      setState(() => _bytes = cached);
      return;
    }
    try {
      final b = await widget.api.bytes(p);
      AuthImage._cache[p] = b;
      if (mounted) setState(() => _bytes = b);
    } catch (_) {}
  }

  @override
  Widget build(BuildContext context) {
    final ph =
        widget.placeholder ??
        Icon(Icons.android, size: (widget.size ?? 48) * 0.7, color: Theme.of(context).colorScheme.primary);
    final child = _bytes == null ? Center(child: ph) : Image.memory(_bytes!, fit: widget.fit, gaplessPlayback: true);
    return widget.size == null ? child : SizedBox.square(dimension: widget.size, child: child);
  }
}
