import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../net/api.dart';
import '../net/dlconn.dart';
import '../nostr/keys.dart';
import '../state.dart';

/// Asks for the nsec once. It is kept (Keystore-encrypted) only after the
/// store accepted it.
class OnboardingPage extends StatefulWidget {
  const OnboardingPage(this.state, {super.key});
  final AppState state;

  @override
  State<OnboardingPage> createState() => _OnboardingPageState();
}

class _OnboardingPageState extends State<OnboardingPage> {
  final _ctl = TextEditingController();
  bool _obscure = true, _busy = false;
  String? _error;
  NostrKeys? _keys;
  bool _generated = false;

  @override
  void dispose() {
    _ctl.clear();
    _ctl.dispose();
    super.dispose();
  }

  void _parse(String v) {
    setState(() {
      _error = null;
      _generated = false;
      try {
        _keys = v.trim().isEmpty ? null : NostrKeys.parse(v);
      } on FormatException catch (e) {
        _keys = null;
        _error = e.message;
      }
    });
  }

  Future<void> _paste() async {
    final d = await Clipboard.getData('text/plain');
    if (d?.text != null) {
      _ctl.text = d!.text!.trim();
      _parse(_ctl.text);
      await Clipboard.setData(const ClipboardData(text: '')); // don't leave the nsec there
    }
  }

  void _generate() {
    final k = NostrKeys.generate();
    _ctl.text = k.nsec;
    setState(() {
      _keys = k;
      _error = null;
      _generated = true;
    });
  }

  Future<void> _enter() async {
    final k = _keys;
    if (k == null) return;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await widget.state.signIn(k);
    } on DlConnException catch (e) {
      setState(() => _error = e.message);
    } on ApiException catch (e) {
      setState(
        () => _error = e.notRegistered
            ? 'Esta chave ainda não está cadastrada na loja. Envie a npub abaixo para o administrador e tente de novo.'
            : e.message,
      );
    } catch (e) {
      setState(() => _error = 'Falha ao entrar: $e');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final t = Theme.of(context).textTheme;
    final k = _keys;
    return Scaffold(
      body: SafeArea(
        child: ListView(
          padding: const EdgeInsets.all(24),
          children: [
            const SizedBox(height: 32),
            Icon(Icons.storefront, size: 64, color: Theme.of(context).colorScheme.primary),
            const SizedBox(height: 16),
            Text('dl_store', style: t.headlineMedium, textAlign: TextAlign.center),
            const SizedBox(height: 8),
            Text(
              'Entre com a sua chave Nostr (nsec). Ela fica guardada no Keystore do aparelho e não é pedida de novo.',
              style: t.bodyMedium,
              textAlign: TextAlign.center,
            ),
            const SizedBox(height: 24),
            TextField(
              controller: _ctl,
              obscureText: _obscure,
              autocorrect: false,
              enableSuggestions: false,
              enableIMEPersonalizedLearning: false,
              keyboardType: TextInputType.visiblePassword,
              decoration: InputDecoration(
                labelText: 'nsec1…',
                border: const OutlineInputBorder(),
                suffixIcon: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    IconButton(
                      tooltip: _obscure ? 'Mostrar' : 'Ocultar',
                      icon: Icon(_obscure ? Icons.visibility : Icons.visibility_off),
                      onPressed: () => setState(() => _obscure = !_obscure),
                    ),
                    IconButton(tooltip: 'Colar', icon: const Icon(Icons.content_paste), onPressed: _paste),
                  ],
                ),
              ),
              onChanged: _parse,
            ),
            if (k != null) ...[
              const SizedBox(height: 16),
              Text('Sua npub (pode compartilhar):', style: t.labelLarge),
              const SizedBox(height: 4),
              SelectableText(k.npub, style: t.bodySmall?.copyWith(fontFamily: 'monospace')),
              Align(
                alignment: Alignment.centerLeft,
                child: TextButton.icon(
                  icon: const Icon(Icons.copy, size: 18),
                  label: const Text('Copiar npub'),
                  onPressed: () => Clipboard.setData(ClipboardData(text: k.npub)),
                ),
              ),
              if (_generated)
                Card(
                  color: Theme.of(context).colorScheme.tertiaryContainer,
                  child: const Padding(
                    padding: EdgeInsets.all(12),
                    child: Text(
                      'Chave nova gerada. Anote a nsec (toque no olho para ver) num lugar seguro: sem ela você perde o acesso. '
                      'Envie a npub para o administrador cadastrar.',
                    ),
                  ),
                ),
            ],
            if (_error != null) ...[
              const SizedBox(height: 16),
              Text(_error!, style: t.bodyMedium?.copyWith(color: Theme.of(context).colorScheme.error)),
            ],
            const SizedBox(height: 24),
            FilledButton(
              onPressed: k == null || _busy ? null : _enter,
              child: _busy
                  ? const SizedBox.square(dimension: 20, child: CircularProgressIndicator(strokeWidth: 2))
                  : const Text('Entrar'),
            ),
            const SizedBox(height: 8),
            TextButton(onPressed: _busy ? null : _generate, child: const Text('Não tenho uma chave: gerar nova')),
          ],
        ),
      ),
    );
  }
}
