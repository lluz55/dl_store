# NixOS module for machines that publish (agents): puts dl-store-mcp on the
# PATH with its settings, declares the publisher nsec as a sops-nix secret and,
# through the Home Manager NixOS module, links the publish-to-dl-store skill
# into every harness's global skills directory.
#
# Requires sops-nix's NixOS module. Skill links need
# home-manager.nixosModules.home-manager; without it set installSkill = false.
self:
{ config, lib, pkgs, options, ... }:
let
  cfg = config.programs.dl-store-mcp;
  wrapper = pkgs.writeShellScriptBin "dl-store-mcp" ''
    export DL_STORE_URL=''${DL_STORE_URL:-${lib.escapeShellArg cfg.url}}
    export DL_STORE_PREFIX=''${DL_STORE_PREFIX:-${lib.escapeShellArg cfg.prefix}}
    export DL_CONN_HOST_NPUB=''${DL_CONN_HOST_NPUB:-${lib.escapeShellArg cfg.hostNpub}}
    export DL_STORE_RELAYS=''${DL_STORE_RELAYS:-${lib.escapeShellArg (lib.concatStringsSep "," cfg.relays)}}
    export DL_STORE_NSEC_FILE=${lib.escapeShellArg config.sops.secrets.${cfg.secretName}.path}
    exec ${cfg.package}/bin/dl-store-mcp "$@"
  '';
  skill = "${cfg.package}/share/dl-store/skills/publish-to-dl-store";
in
{
  options.programs.dl-store-mcp = {
    enable = lib.mkEnableOption "the dl_store publisher (MCP + CLI + skill)";
    package = lib.mkOption {
      type = lib.types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
    };
    user = lib.mkOption {
      type = lib.types.str;
      description = "User who runs the agents: owns the secret and gets the skill.";
    };
    secretName = lib.mkOption {
      type = lib.types.str;
      default = "dl_store_mcp/nsec";
      description = "Key in the sops file. Its npub must be a publisher in services.dl-store and authorized in dl_conn.";
    };
    sopsFile = lib.mkOption { type = lib.types.nullOr lib.types.path; default = null; };
    url = lib.mkOption { type = lib.types.str; default = "https://dl-conn.tailb4704.ts.net"; };
    prefix = lib.mkOption { type = lib.types.str; default = "/store"; };
    hostNpub = lib.mkOption {
      type = lib.types.str;
      default = "npub1aqhxgs6ffpngjakhfy8hertd5argh5nvh57cha8fld222fvhlpfqdrth77";
      description = "The dl_conn host's npub.";
    };
    relays = lib.mkOption {
      type = lib.types.listOf lib.types.str;
      default = [ "wss://relay.damus.io" "wss://nos.lol" "wss://relay.primal.net" "wss://nostr.mom" "wss://relay.snort.social" ];
    };
    installSkill = lib.mkOption { type = lib.types.bool; default = true; };
    skillDirs = lib.mkOption {
      type = lib.types.listOf lib.types.str;
      default = [
        ".agents/skills" # shared convention: opencode, pi, codex, amp…
        ".claude/skills" # Claude Code
        ".config/opencode/skills"
        ".pi/agent/skills"
        ".codex/skills"
        ".gemini/skills" # Gemini CLI / agy
      ];
      description = "Global skill directories, relative to the user's home.";
    };
  };

  config = lib.mkIf cfg.enable (lib.mkMerge [
    {
      sops.secrets.${cfg.secretName} = {
        owner = cfg.user;
        mode = "0400";
      } // lib.optionalAttrs (cfg.sopsFile != null) { inherit (cfg) sopsFile; };
      environment.systemPackages = [ wrapper ];
    }
    (lib.optionalAttrs (options ? home-manager) {
      home-manager.users.${cfg.user} = lib.mkIf cfg.installSkill {
        home.file = lib.listToAttrs (map (d: {
          name = "${d}/publish-to-dl-store";
          value.source = skill;
        }) cfg.skillDirs);
      };
    })
  ]);
}
