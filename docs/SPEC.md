# dl_store — SPEC v0.1 (2026-12-12)

Loja Android privada com **auto update** para os meus apps. Diferencial em
relação ao dl_conn: o dl_conn só distribui/expõe serviços; a dl_store mantém os
apps instalados atualizados no aparelho.

## Peças

| Peça | Stack | Onde roda |
|---|---|---|
| `backend/` — `dl-store` daemon | Go | n100, módulo NixOS, atrás do proxy do dl_conn em `https://dl-conn.tailb4704.ts.net/store/` |
| `app/` — loja Android | Flutter | aparelhos (lluz, fiama, maria…) |
| `cmd/dl-store-mcp` — MCP stdio + CLI | Go (mesmo módulo) | qualquer máquina com harness de IA |
| `skills/` — `SKILL.md` | agentskills | qualquer harness |
| `flake.nix` | Nix | packages (`dl-store`, `dl-store-mcp`, apk), devShell, `nixosModules.default` importado pelo n100 |

## Identidades e acesso

- **Usuários e grupos declarados no Nix** (módulo NixOS do n100):
  ```nix
  services.dl-store.users  = { lluz = "npub1…"; fiama = "npub1…"; maria = "npub1…"; };
  services.dl-store.groups = { todos = [ "lluz" "fiama" "maria" ]; };
  services.dl-store.publishers = [ "lluz" ];   # quem pode publicar (npub do MCP)
  ```
- **Acesso por app** (quem vê o app) e **público por release** (quem recebe
  aquela versão) ficam no banco, definidos via MCP. O público do release vale por
  padrão o acesso do app; pode ser reduzido (ex.: beta só para lluz).
- Um aparelho só vê apps e releases cujo público inclui o seu npub.

## Autenticação (dupla camada)

1. **dl_conn**: o app faz o handshake Nostr do dl_conn (o mesmo protocolo que o
   dl-conn-mcp usa, ver `dl_conn/docs/okf/concepts/protocol.md`) e obtém a
   sessão. Por isso todo npub da loja precisa estar também em
   `dl-conn.authorizedNpubs` (o flake do n100 pode derivar essa lista de
   `services.dl-store.users` para não duplicar à mão).
2. **dl_store**: cada requisição leva **NIP-98** (evento kind 27235 assinado,
   com URL, método e hash do corpo, janela de 60 s) num header próprio
   (`X-Nostr-Auth`), já que o dl_conn remove `Authorization`. Cada evento leva uma tag `nonce`, para duas requisições iguais no mesmo segundo não caírem como replay.

## nsec no aparelho

- Pedido **uma única vez**, no primeiro uso; validado (bech32 → pubkey) e
  mostrado como npub + nome do registro ("Olá, fiama").
- Guardado com `flutter_secure_storage` (EncryptedSharedPreferences com chave do
  Android Keystore), nunca em prefs comuns nem em log. O npub e a sessão
  dl_conn ficam em cache local, sem precisar digitar de novo.
- Opcional: desbloqueio biométrico para abrir a loja. Botão "Sair" apaga a nsec.
- `android:allowBackup="false"` para a nsec não ir para o backup.

## Release

Metadados vindos do agente: `name`, `description`, `changelog` (markdown),
`channel` (`stable`|`beta`), `audience` (usuários/grupos), `icon`,
`screenshots[]`.

Metadados extraídos **pelo backend** do próprio APK (o agente não consegue
rotular errado): `packageName`, `versionCode`, `versionName`, `minSdk`,
sha256 do certificado de assinatura e sha256 do arquivo.

Regras do backend:
- `versionCode` precisa ser maior que o último do mesmo canal.
- O certificado de assinatura precisa ser igual ao da primeira release do app,
  senão recusa (o Android rejeitaria a atualização de qualquer forma).
- Gravação atômica; APKs em `/var/lib/dl-store/apps/` e catálogo em `catalog.json` (escala de uso pessoal; sem SQLite). Mantém as últimas 5 releases por canal.

## Auto update (notificar + 1 toque)

- **WorkManager** periódico (padrão 6 h, mínimo do Android 15 min) e ao abrir
  o app: compara os pacotes instalados com o catálogo do canal escolhido por app.
- Ao achar uma versão nova: baixa em segundo plano, confere o sha256 e
  notifica "fiama-app 1.4.0 disponível". O toque abre o instalador do sistema
  (`PackageInstaller` session, `REQUEST_INSTALL_PACKAGES`).
- **Push via Nostr**: a cada release, o backend (com nsec própria em sops)
  envia um DM NIP-44 a cada npub do público. Com o app aberto, a assinatura no
  relay dispara a verificação na hora. Em segundo plano o Android não mantém um
  websocket vivo sem serviço em primeiro plano, então ali vale o WorkManager.
- A própria loja é um app do catálogo e se atualiza do mesmo jeito.
- Canal (stable/beta) escolhido por app, em cada aparelho.

## MCP / CLI / skill

Binário `dl-store-mcp`: `dl-store-mcp serve` (MCP stdio) e
`dl-store-mcp publish …` (CLI para harnesses sem MCP). Assina com nsec via
sops-nix (`DL_STORE_NSEC_FILE`), nunca recebida como argumento.

Ferramentas:
- `list_audience`: usuários e grupos do registro, para o agente resolver
  "só pra fiama" ou "todos menos a maria" em nomes.
- `list_apps` / `get_app`: catálogo, versões e público atuais.
- `publish_release`: `path`, metadados acima, `audience`, `channel`.
- `set_app_access`: quem vê o app.
- `set_release_audience`: amplia ou reduz o público de uma release já
  publicada (ex.: promover a beta da lluz para todos).

Skill `publish-to-dl-store`: achar o APK e o changelog (CHANGELOG.md e
commits), confirmar o público com o usuário quando ele não tiver dito,
publicar e informar quem recebe.

## Fora da v1

Rollback/despublicar, instalação silenciosa (Shizuku), estatísticas de instalação.
