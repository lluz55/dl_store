---
name: publish-to-dl-store
description: Publish or launch an Android app release (APK) to the dl_store, the private Android store with auto update on the n100, choosing who receives it. Use when the user asks to publish, release, launch, ship, deploy or send an APK/Android build/new version to the store, to lluz, fiama, maria or any group, to promote a beta, or to change who can see an app. Replaces the old publish-apk/dl-conn-mcp flow.
---

# Publish to the dl_store

Devices running the store get a notification and update with one tap. A
release reaches exactly the people in its **audience**, so get that right.

Two ways to drive the store. Use the first that exists:

1. **MCP tools** (server `dl-store-mcp`): `list_audience`, `list_apps`,
   `publish_release`, `set_app_access`, `set_release_audience`,
   `add_user`, `remove_user`, `set_group`, `remove_group`.
2. **CLI** (`dl-store-mcp` on PATH), for harnesses without MCP:
   `dl-store-mcp audience`, `dl-store-mcp apps`,
   `dl-store-mcp publish --apk … --audience …`,
   `dl-store-mcp access <pkg> <who,who>`,
   `dl-store-mcp audience-set <pkg> <versionCode> [who,who]`,
   `dl-store-mcp user-add <name> <npub>`, `dl-store-mcp user-rm <name>`,
   `dl-store-mcp group-set <group> <user,user>` (`group-add` extends), `dl-store-mcp group-rm <group>`.

## Steps

1. **Who gets it.** Call `list_audience` and turn what the user said into
   user and group names from that list:
   - "só pra fiama" → `audience: ["fiama"]`
   - "pra todo mundo" → the group that holds everyone (e.g. `todos`), or omit
     `audience` so it goes to everyone who can see the app
   - "todos menos a maria" → list the remaining users explicitly
   - a person not in the list → they need to be registered first. If the
     user gave their npub (`npub1…`), call `add_user` with a short lowercase
     name, then use it. If not, ask for the npub (the store app shows it on
     its first screen, and "gerar nova chave" creates one). Never guess an
     npub, never accept an `nsec` (tell the user it is secret), and never
     invent a name that the user did not mean.

   If the user did not say who, **ask** before publishing. The exception is
   an app that already exists whose last releases all went to the same
   audience: propose that audience and confirm it.
2. **Find the APK.** Flutter: `build/app/outputs/flutter-apk/app-release.apk`.
   Gradle: `app/build/outputs/apk/release/*.apk`. If it is missing or older
   than the sources, build it with the project's own command (heavy builds go
   through the machine's queue if it has one, e.g. `cq run -- flutter build apk --release`).
   It must be **release-signed** with the app's usual key. The store refuses
   a different certificate, and so would Android.
3. **versionCode.** The server reads `versionCode`/`versionName` from the APK.
   They must be higher than every release in the same channel
   (`list_apps` shows them). Bump `version: x.y.z+N` in `pubspec.yaml`
   (or `versionCode` in Gradle) and rebuild if needed.
4. **Texts.**
   - `changelog`: user-facing, short markdown, in the app's language. Build
     it from `CHANGELOG.md` (the section for this version) or from the commit
     subjects since the last release tag. Leave out internal refactors.
   - First release only: `name` (required), `summary` (one line),
     `description`, `access` (who can see the app, required), and `icon`
     plus `screenshots` if the repo has them (e.g. `assets/icon.png`,
     `fastlane/metadata/android/*/images/`).
   - Later releases: omit what did not change; omitted fields are kept.
5. **Channel.** `stable` unless the user says beta/teste. A beta for a few
   people is usually `channel: "beta"` with a small `audience`.
6. **Publish** with `publish_release`, using absolute paths. Set
   `expect_package` to the applicationId you expect.
7. **Report** in one or two lines: app, version (versionCode), channel and
   **who will receive it**, from the tool's "Recebem:" line.

## Other requests

- "adiciona o joão, npub1…" → `add_user` (name `joao`). Added people can
  see and receive apps but never publish (only Nix or the host CLI
  `dl-store-users` grant that). Their npub is authorized in dl_conn by the
  host within seconds, so the phone can sign in right away.
- "cria o grupo família com lluz e fiama" → `set_group` (`replace: true`);
  "põe a maria em todos" → `set_group` with `replace: false`.
- After adding someone, they still need access to each app: `set_app_access`
  with the app's current access plus the new name (or a group that holds them).

- "libera a beta pra todo mundo" → `set_release_audience` with
  `audience: []` (= everyone with access) or the group name. People who gain
  the release are notified.
- "a maria também pode ver o app" → `set_app_access` with the full new list
  (it replaces the old one: read it with `list_apps` first).

## Errors

- `409 … versionCode` → bump the version and rebuild. `409 … certificate` →
  wrong keystore. Do not try to work around it.
- `unknown user or group` → re-read `list_audience` and fix the names.
- `no answer from the dl_conn host` / `not authorized in dl_conn` → the
  publisher's npub is missing from dl_conn, or dl_conn is down. Tell the user
  and stop. Do not retry in a loop: each try asks the host for a new token.
- `this key is not registered in the store` / `is not a publisher` → the
  publisher npub must be in `services.dl-store.users` and `publishers` on the
  n100.
- `nsec file not readable` → the sops secret is not set up on this machine.
  Tell the user to run `scripts/set-nsec.sh` from the dl_store repo in their
  own terminal.

## Rules

- **Never** read, print, copy or ask for the nsec, or the file in
  `DL_STORE_NSEC_FILE`, and never pass an nsec as an argument. The tool signs
  for you.
