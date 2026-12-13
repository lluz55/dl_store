{
  description = "dl_store: loja Android privada com auto update (backend Go, app Flutter, MCP de publicação)";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    android-nixpkgs = {
      url = "github:tadfisher/android-nixpkgs/stable";
      inputs.nixpkgs.follows = "nixpkgs";
    };
  };

  outputs = { self, nixpkgs, android-nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" ];
      forAll = f: nixpkgs.lib.genAttrs systems (s: f s nixpkgs.legacyPackages.${s});
      version = "0.1.0";
    in
    {
      packages = forAll (system: pkgs: rec {
        # Os dois binários e as skills saem do mesmo módulo Go.
        dl-store = pkgs.buildGoModule {
          pname = "dl-store";
          inherit version;
          src = nixpkgs.lib.cleanSourceWith {
            src = self;
            filter = path: _type:
              let rel = nixpkgs.lib.removePrefix (toString self + "/") (toString path);
              in !(nixpkgs.lib.hasPrefix "app" rel);
          };
          subPackages = [ "cmd/dl-store" "cmd/dl-store-mcp" ];
          vendorHash = "sha256-ol0Rvryphbdw1YMVSBs8/feWtCkA5QLeM1wlvsjWAdE=";
          env.CGO_ENABLED = "0";
          ldflags = [ "-s" "-w" "-X main.version=${version}" ];
          postInstall = ''
            mkdir -p $out/share/dl-store
            cp -r ${self}/skills $out/share/dl-store/
          '';
          meta.mainProgram = "dl-store";
        };
        default = dl-store;
      });

      nixosModules = {
        # Servidor (n100): daemon atrás do proxy do dl_conn.
        default = import ./nix/server-module.nix self;
        server = import ./nix/server-module.nix self;
        # Cliente (máquinas com agentes): dl-store-mcp + skill em todos os harnesses.
        mcp = import ./nix/mcp-module.nix self;
      };

      devShells = forAll (system: pkgs:
        let
          android-sdk = android-nixpkgs.sdk.${system} (sdk: with sdk; [
            cmdline-tools-latest
            build-tools-35-0-0
            build-tools-36-0-0
            platform-tools
            platforms-android-36
            platforms-android-37-0
            platforms-android-35
            ndk-28-2-13676358
            cmake-3-22-1
          ]);
        in
        {
          default = pkgs.mkShell {
            packages = with pkgs; [ go gopls golangci-lint sops age ];
          };
          # Shell do app Flutter (APK). Mesmo arranjo do dl_launcher.
          android = pkgs.mkShell {
            packages = [ android-sdk pkgs.flutter pkgs.jdk17 pkgs.gradle ];
            shellHook = ''
              export JAVA_HOME="${pkgs.jdk17}"
              export PATH="$ANDROID_HOME/build-tools/35.0.0:$PATH"
              if [ -d app/android ]; then
                cat > app/android/local.properties <<EOF
              sdk.dir=$ANDROID_HOME
              ndk.dir=$ANDROID_HOME/ndk/28.2.13676358
              flutter.sdk=${pkgs.flutter}
              EOF
                sed -i 's/^ *//' app/android/local.properties
              fi
              # aapt2 do Maven não roda no NixOS (ver dl_launcher/flake.nix).
              GRADLE_USER_HOME="''${GRADLE_USER_HOME:-$HOME/.gradle}"
              mkdir -p "$GRADLE_USER_HOME"
              AAPT2="$ANDROID_HOME/build-tools/35.0.0/aapt2"
              PROPS="$GRADLE_USER_HOME/gradle.properties"
              if [ -f "$PROPS" ] && grep -q "android.aapt2FromMavenOverride" "$PROPS"; then
                sed -i "s|android.aapt2FromMavenOverride=.*|android.aapt2FromMavenOverride=$AAPT2|" "$PROPS"
              else
                echo "android.aapt2FromMavenOverride=$AAPT2" >> "$PROPS"
              fi
            '';
          };
        });
    };
}
