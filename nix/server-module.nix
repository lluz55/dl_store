# NixOS module for the store backend (host: n100).
#
# The daemon listens on loopback; dl_conn proxies https://<dl_conn>/store/ to
# it. Two optional integrations with dl_conn:
#   - dlConn.servicesDir: links a drop-in service file (prefix /store) into
#     dl_conn's watched services directory (hot reload, no restart);
#   - dlConn.authorizeUsers: adds every store user's npub to dl_conn's
#     allowlist (`dl_conn npubs add`, idempotent, then `systemctl reload`),
#     so the two auth layers never need the same npub typed twice.
self:
{ config, lib, pkgs, ... }:
let
  cfg = config.services.dl-store;
  inherit (lib) mkOption mkEnableOption types mkIf;

  configJSON = pkgs.writeText "dl-store-config.json" (builtins.toJSON ({
    listen = cfg.listen;
    publicURL = cfg.publicURL;
    dataDir = cfg.dataDir;
    maxApkMB = cfg.maxApkMB;
    keepReleases = cfg.keepReleases;
    users = cfg.users;
    groups = cfg.groups;
    publishers = cfg.publishers;
    relays = cfg.relays;
  } // lib.optionalAttrs (cfg.nsecFile != null) {
    nsecFile = "/run/credentials/dl-store.service/nsec";
  }));

  port = lib.last (lib.splitString ":" cfg.listen);

  dropIn = pkgs.writeText "dl-store.yaml" ''
    id: "dl-store"
    name: "dl_store"
    icon: "store"
    description: "Loja Android (API)"
    prefix: "${cfg.dlConn.prefix}"
    target: "http://127.0.0.1:${port}"
    stripPrefix: true
    hidden: true
  '';

  # dl_conn runs with DynamicUser, so its state lives under the root-only
  # /var/lib/private. A privileged ExecStartPre collects the npubs (Nix users
  # plus runtime ones from the store's registry.json); the main step runs as
  # dl_conn's dynamic user with its StateDirectory (systemd gives both the
  # same uid), adds them to the allowlist and leaves a flag; a privileged
  # ExecStartPost then reloads dl_conn. A path unit re-runs it whenever the
  # store's registry.json changes (users added through the MCP).
  overlayPath = "/var/lib/private/${lib.removePrefix "/var/lib/" cfg.dataDir}/registry.json";

  collectScript = pkgs.writeShellScript "dl-store-authorize-collect" ''
    set -eu
    out=/run/dl-store-authorize/npubs
    printf '%s\n' ${lib.escapeShellArgs (lib.attrValues cfg.users)} > "$out"
    if [ -s ${overlayPath} ]; then
      ${pkgs.jq}/bin/jq -r '.users // {} | .[]' ${overlayPath} >> "$out"
    fi
    chmod 0644 "$out"
  '';

  authorizeScript = pkgs.writeShellScript "dl-store-authorize-npubs" ''
    set -eu
    rm -f "$RUNTIME_DIRECTORY/added"
    while read -r npub; do
      [ -n "$npub" ] || continue
      out=$(${cfg.dlConn.package}/bin/dl_conn npubs add --no-reload --json \
          --config ${lib.escapeShellArg cfg.dlConn.configFile} "$npub")
      case "$out" in *'"status": "added"'*) touch "$RUNTIME_DIRECTORY/added"; echo "authorized in dl_conn: $npub" ;; esac
    done < "$RUNTIME_DIRECTORY/npubs"
  '';

  reloadScript = pkgs.writeShellScript "dl-store-authorize-reload" ''
    if [ -e /run/dl-store-authorize/added ]; then
      ${config.systemd.package}/bin/systemctl kill --kill-whom=main --signal=HUP dl-conn.service || \
        echo "dl-conn reload failed; the new npubs apply on its next start" >&2
    fi
  '';

  # `dl-store-users`: runtime users/groups on the host. Edits
  # <dataDir>/registry.json as the service's dynamic user, authorizes new
  # npubs in dl_conn (as dl_conn's dynamic user) and reloads both daemons.
  usersCli = pkgs.writeShellScriptBin "dl-store-users" ''
    set -eu
    if [ "$(id -u)" != 0 ]; then exec /run/wrappers/bin/sudo "$0" "$@"; fi
    sd=${config.systemd.package}/bin
    as() { # as <user> <statedir> cmd...
      u=$1 d=$2; shift 2
      "$sd/systemd-run" --wait --pipe --quiet --collect \
        -p DynamicUser=yes -p User="$u" -p StateDirectory="$d" -p UMask=0027 "$@"
    }
    as dl-store ${lib.escapeShellArg (lib.removePrefix "/var/lib/" cfg.dataDir)} \
      ${cfg.package}/bin/dl-store --config ${configJSON} "$@"
    case "''${1:-} ''${2:-}" in
      "users list") exit 0 ;;
      "users add")
        ${lib.optionalString cfg.dlConn.authorizeUsers ''
          npub=""
          for a in "''${@:3}"; do case "$a" in --*) ;; *) npub=$a ;; esac; done
          if as ${cfg.dlConn.user} dl-conn ${cfg.dlConn.package}/bin/dl_conn npubs add --no-reload --json \
              --config ${lib.escapeShellArg cfg.dlConn.configFile} "$npub" | grep -q '"status": "added"'; then
            echo "autorizada no dl_conn: $npub"
            "$sd/systemctl" kill --kill-whom=main --signal=HUP dl-conn.service || echo "reload do dl-conn falhou; vale no próximo start" >&2
          fi
        ''} ;;
    esac
    "$sd/systemctl" reload dl-store.service
  '';
in
{
  options.services.dl-store = {
    enable = mkEnableOption "the dl_store backend";
    package = mkOption {
      type = types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
    };
    listen = mkOption {
      type = types.str;
      default = "127.0.0.1:9120";
      description = "Loopback address; only dl_conn reaches it.";
    };
    publicURL = mkOption {
      type = types.str;
      default = "https://dl-conn.tailb4704.ts.net/store";
      description = "The URL clients sign in NIP-98 (dl_conn public URL + prefix).";
    };
    dataDir = mkOption {
      type = types.str;
      default = "/var/lib/dl-store";
    };
    maxApkMB = mkOption { type = types.int; default = 300; };
    keepReleases = mkOption {
      type = types.int;
      default = 5;
      description = "Releases kept per app and channel (older APK files are deleted). 0 keeps all.";
    };
    users = mkOption {
      type = types.attrsOf types.str;
      default = { };
      example = { lluz = "npub1…"; fiama = "npub1…"; };
      description = "Named identities: name → npub. Names: [a-z0-9_-].";
    };
    groups = mkOption {
      type = types.attrsOf (types.listOf types.str);
      default = { };
      example = { todos = [ "lluz" "fiama" "maria" ]; };
    };
    publishers = mkOption {
      type = types.listOf types.str;
      default = [ ];
      description = "Users allowed to publish (the npub of each machine's dl-store-mcp).";
    };
    relays = mkOption {
      type = types.listOf types.str;
      default = [ "wss://relay.damus.io" "wss://nos.lol" "wss://relay.primal.net" "wss://nostr.mom" "wss://relay.snort.social" ];
      description = "Relays for release push DMs (same as dl_conn's, so the app needs one set).";
    };
    nsecFile = mkOption {
      type = types.nullOr types.str;
      default = null;
      description = "The store's own nsec (sops secret) used to sign release push DMs. null disables push.";
    };
    dlConn = {
      prefix = mkOption { type = types.str; default = "/store"; };
      servicesDir = mkOption {
        type = types.nullOr types.str;
        default = null;
        description = "dl_conn's watched services directory; a drop-in for the store is linked there.";
      };
      authorizeUsers = mkOption {
        type = types.bool;
        default = true;
        description = "Add every store user to dl_conn's allowlist.";
      };
      configFile = mkOption { type = types.str; default = "/var/lib/dl-conn/config.yaml"; };
      user = mkOption { type = types.str; default = "dl-conn"; };
      package = mkOption {
        type = types.package;
        default = config.services.dl-conn.package;
        defaultText = lib.literalExpression "config.services.dl-conn.package";
      };
    };
  };

  config = mkIf cfg.enable {
    environment.systemPackages = [ usersCli ];

    assertions = [
      { assertion = lib.all (n: lib.hasPrefix "npub1" n) (lib.attrValues cfg.users);
        message = "services.dl-store.users values must be npub1… (dl_conn's allowlist takes npubs)"; }
    ];

    systemd.services.dl-store = {
      description = "dl_store — loja Android (backend)";
      wantedBy = [ "multi-user.target" ];
      after = [ "network-online.target" ];
      wants = [ "network-online.target" ];
      restartTriggers = [ configJSON ];
      serviceConfig = {
        ExecStart = "${cfg.package}/bin/dl-store --config ${configJSON}";
        ExecReload = "${pkgs.coreutils}/bin/kill -HUP $MAINPID";
        DynamicUser = true;
        StateDirectory = lib.removePrefix "/var/lib/" cfg.dataDir;
        StateDirectoryMode = "0750";
        LoadCredential = lib.optional (cfg.nsecFile != null) "nsec:${cfg.nsecFile}";
        Restart = "on-failure";
        RestartSec = 5;
        # Hardening
        NoNewPrivileges = true;
        ProtectSystem = "strict";
        ProtectHome = true;
        PrivateTmp = true;
        PrivateDevices = true;
        ProtectKernelTunables = true;
        ProtectKernelModules = true;
        ProtectControlGroups = true;
        RestrictAddressFamilies = [ "AF_INET" "AF_INET6" "AF_UNIX" ];
        RestrictNamespaces = true;
        LockPersonality = true;
        MemoryDenyWriteExecute = true;
        SystemCallArchitectures = "native";
        UMask = "0027";
      };
    };

    systemd.tmpfiles.rules = lib.optional (cfg.dlConn.servicesDir != null)
      "L+ ${cfg.dlConn.servicesDir}/dl-store.yaml - - - - ${dropIn}";

    systemd.services.dl-store-authorize = mkIf cfg.dlConn.authorizeUsers {
      description = "Authorize dl_store users in dl_conn's allowlist";
      wantedBy = [ "multi-user.target" ];
      after = [ "dl-conn.service" ];
      wants = [ "dl-conn.service" ];
      restartTriggers = [ authorizeScript collectScript ];
      serviceConfig = {
        Type = "oneshot";
        ExecStartPre = "+${collectScript}";
        ExecStart = authorizeScript;
        ExecStartPost = "+${reloadScript}";
        DynamicUser = true;
        User = cfg.dlConn.user;
        StateDirectory = "dl-conn";
        RuntimeDirectory = "dl-store-authorize";
      };
    };

    systemd.paths.dl-store-authorize = mkIf cfg.dlConn.authorizeUsers {
      description = "Re-authorize dl_store users when the runtime registry changes";
      wantedBy = [ "multi-user.target" ];
      pathConfig.PathChanged = overlayPath;
    };
  };
}
