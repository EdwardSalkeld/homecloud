{
  description = "Homecloud, a personal file store";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.11";

  outputs =
    { nixpkgs, ... }:
    let
      forAllSystems =
        make:
        nixpkgs.lib.genAttrs [ "x86_64-linux" "aarch64-linux" ] (
          system: make nixpkgs.legacyPackages.${system}
        );
    in
    {
      packages = forAllSystems (
        pkgs:
        let
          version = "1.0.0";
          web = pkgs.buildNpmPackage {
            pname = "homecloud-web";
            inherit version;
            src = ./web;
            npmDepsHash = "sha256-im6KmBBXAPBuPwG68SMLKj5iqm/fun14u5mmD5PeYmQ=";
            installPhase = ''
              runHook preInstall
              cp -r dist "$out"
              runHook postInstall
            '';
          };
        in
        {
          inherit web;
          default = pkgs.buildGoModule {
            pname = "homecloud";
            inherit version;
            src = pkgs.lib.fileset.toSource {
              root = ./.;
              fileset = pkgs.lib.fileset.unions [
                ./cmd
                ./go.mod
                ./go.sum
                ./internal
                ./web/embed.go
              ];
            };
            vendorHash = "sha256-9itC1ClHBN4XsS+OsS0tvBvPUIopiHkR9XnsCpfyNog=";
            subPackages = [ "cmd/homecloud" ];
            env.CGO_ENABLED = 0;
            preBuild = "cp -r ${web} web/dist";
            # The tests need Postgres and an S3 server, so CI runs them.
            doCheck = false;
            meta.mainProgram = "homecloud";
          };
        }
      );

      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages = [
            pkgs.chromium
            pkgs.curl
            pkgs.go
            pkgs.nodejs_24
            pkgs.postgresql_18
            pkgs.rustfs
          ];
          CHROMIUM_PATH = "${pkgs.chromium}/bin/chromium";
        };
      });

      formatter = forAllSystems (pkgs: pkgs.nixfmt-tree);
    };
}
