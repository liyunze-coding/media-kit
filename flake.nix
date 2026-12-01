{
  description = "RythonDev Media Kit development environment";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
  };

  outputs =
    { nixpkgs, ... }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "aarch64-darwin"
      ];
      forAllSystems =
        f:
        nixpkgs.lib.genAttrs systems (
          system:
          f {
            pkgs = nixpkgs.legacyPackages.${system};
          }
        );
    in
    {
      devShells = forAllSystems (
        { pkgs }:
        {
          default = pkgs.mkShell {
            name = "media-kit-dev";

            packages = with pkgs; [
              go_1_26
              gopls
              bun
              nodejs_24
              sqlite
            ];

            env = {
              CGO_ENABLED = "0";
            };

            shellHook = ''
              echo "media-kit dev shell ready"
              echo "  go:      $(go version)"
              echo "  bun:     $(bun --version)"
              echo "  node:    $(node --version)"
              echo "  sqlite3: $(sqlite3 --version | cut -d' ' -f1)"
            '';
          };
        }
      );

      formatter = forAllSystems ({ pkgs }: pkgs.nixfmt);
    };
}
