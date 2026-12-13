# dl_store

Loja Android privada com **auto update** para os meus apps.

| Peça | Onde |
|---|---|
| Backend Go `dl-store` (`cmd/dl-store`, `internal/`) | n100, atrás do dl_conn em `https://dl-conn.tailb4704.ts.net/store` |
| App Flutter (`app/`) | aparelhos; `com.lluz.dl_store`, assinado com a chave do dl_launcher |
| `dl-store-mcp` (MCP stdio + CLI) | máquinas com agentes de IA |
| Skill `skills/publish-to-dl-store` | todos os harnesses (claude, opencode, pi, codex, agy) |

Visão completa e decisões: [docs/SPEC.md](docs/SPEC.md).

## Como funciona

- **Dupla autenticação.** O app (e o MCP) faz o handshake Nostr do dl_conn
  (DM NIP-44 → token → `POST /auth` → cookie `dl_conn_session`) e assina cada
  requisição à loja com NIP-98 no header `X-Nostr-Auth`.
- **Quem vê o quê.** Usuários e grupos são declarados no Nix do n100
  (`services.dl-store.users/groups`). Quem vê cada app (`access`) e quem recebe
  cada release (`audience`) é decidido na publicação, pelo agente, a partir do
  que você pedir ("só pra fiama", "beta só pra mim", "libera pra todos").
- **Verdade do APK.** `package`, `versionCode`, `versionName` e o certificado
  saem do próprio APK. A loja recusa versionCode antigo e certificado diferente.
- **Auto update.** O WorkManager verifica a cada 6 h (configurável), baixa e
  confere o sha256 em segundo plano e notifica. O toque instala via
  `PackageInstaller`. No Android 12+, atualizações de apps que a loja instalou
  podem dispensar o diálogo do sistema. Com o app aberto, um DM Nostr da loja
  dispara a verificação na hora.
- **nsec no aparelho.** Pedida uma vez, guardada com `flutter_secure_storage`
  (chave no Android Keystore), fora de backups, com biometria opcional e
  "Sair" que apaga. O app também gera uma chave nova e mostra a npub para
  cadastro.

## Desenvolvimento

```sh
nix develop                      # Go
cq run -- go test -race ./...
nix develop .#android            # Flutter + Android SDK
cq run -- bash -c 'cd app && flutter test'
cq run -- bash -c 'cd app && flutter build apk --release'
go run ./tools/dartvectors > app/test/fixtures/nostr_vectors.json   # vetores go-nostr para os testes Dart
```

## Implantação

### n100 (servidor)

`hosts/n100/default.nix` importa `nixosModules.server` deste repo (checkout em
`/home/lluz/dev/dl_store`) e configura `services.dl-store`:

```nix
services.dl-store = {
  enable = true;
  users = { lluz = "npub1…"; fiama = "npub1…"; maria = "npub1…"; agente-s14 = "npub1…"; };
  groups.todos = [ "lluz" "fiama" "maria" ];
  publishers = [ "agente-s14" ];
  dlConn.servicesDir = "/home/lluz/.config/dl-conn/services.d";
  nsecFile = config.sops.secrets."dl_store/nsec".path;   # opcional: push via Nostr
};
```

O módulo cria um drop-in `dl-store.yaml` no `servicesDir` do dl_conn (prefixo
`/store`, recarga a quente). A unit `dl-store-authorize` roda
`dl_conn npubs add` para cada usuário: um único cadastro serve às duas camadas.

### Máquinas com agentes (s14)

```nix
imports = [ inputs.dl-store.nixosModules.mcp ];
programs.dl-store-mcp = { enable = true; user = "lluz"; secretName = "dl_conn_mcp/nsec"; };
```

Põe `dl-store-mcp` no PATH, declara a nsec no sops e linka a skill em todos os
diretórios globais de skills. Para registrar no Claude Code:
`claude mcp add -s user dl-store-mcp -- dl-store-mcp`. Nos outros harnesses,
aponte o MCP stdio para `dl-store-mcp`.

### Chaves

`scripts/set-nsec.sh [arquivo-sops] [chave]` grava uma nsec no sops lendo do
terminal, sem eco, sem argv e sem arquivo em claro. Ele se recusa a rodar sem
TTY, ou seja, um agente não consegue rodá-lo por você.

## Publicar (agente ou CLI)

```sh
dl-store-mcp audience
dl-store-mcp publish --apk "$PWD/build/app/outputs/flutter-apk/app-release.apk" \
  --name "Meu App" --access todos --audience fiama --changelog-file CHANGELOG.md
dl-store-mcp audience-set com.lluz.meuapp 12            # libera a release 12 para todos com acesso
```
