#!/usr/bin/env bash
# Store the dl_store nsec (dl-store-mcp publisher or the store push key) in a sops file without it touching argv, the
# shell history, the screen or any file in clear text.
#
#   scripts/set-nsec.sh [sops-file] [key]
#   default: ~/nixos-config/secrets/secrets.yaml  dl_store_mcp/nsec
#
# Run it in your own terminal, not through an agent.
set -euo pipefail

file=${1:-$HOME/nixos-config/secrets/secrets.yaml}
key=${2:-dl_store_mcp/nsec}

if [[ ! -t 0 ]]; then
  echo "error: run this in an interactive terminal (stdin is not a TTY)" >&2
  exit 1
fi
[[ -f $file ]] || { echo "error: $file not found" >&2; exit 1; }
file=$(realpath "$file")

sops_cmd=(sops)
command -v sops >/dev/null || sops_cmd=(nix run nixpkgs#sops --)

# ["dl_conn_mcp"]["nsec"] from dl_conn_mcp/nsec
index=""
IFS=/ read -ra parts <<<"$key"
for p in "${parts[@]}"; do index+="[\"$p\"]"; done

IFS= read -rsp "nsec (input hidden): " nsec; echo
trap 'unset nsec' EXIT
nsec=${nsec//[[:space:]]/}
if [[ ! $nsec =~ ^nsec1[02-9ac-hj-np-z]{58}$ ]]; then
  echo "error: that does not look like an nsec (nsec1 + 58 bech32 chars); nothing written" >&2
  exit 1
fi

# The value goes as a JSON string on stdin (--value-stdin), never in argv.
printf '"%s"' "$nsec" | ("${sops_cmd[@]}" set --value-stdin "$file" "$index")
echo "ok: stored at $key in $file"
echo "next: sudo nixos-rebuild switch --flake ~/nixos-config#$(hostname)"
