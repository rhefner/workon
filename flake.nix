{
  description = "Git worktree setup, switching, and organization CLI & TUI";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";
  };

  outputs = { self, nixpkgs }:
    let
      systems = [ "aarch64-darwin" "x86_64-darwin" "x86_64-linux" "aarch64-linux" ];
      forAllSystems = nixpkgs.lib.genAttrs systems;
      mkPackage = pkgs: pkgs.buildGoModule {
        pname = "workon";
        version = "0.1.0";
        src = ./.;
        vendorHash = "sha256-i7iMej6SH9OCeO5SXt/DcfDBH+VVFbw+HD0S6XwXABY=";
        subPackages = [ "cmd/workon" ];
        env.CGO_ENABLED = "0";
        meta = with pkgs.lib; {
          description = "Git worktree setup, switching, and organization TUI";
          homepage = "https://github.com/rhefner/workon";
          license = licenses.mit;
          platforms = platforms.unix;
          mainProgram = "workon";
        };
      };
    in
    {
      packages = forAllSystems (system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
          pkg = mkPackage pkgs;
        in
        {
          default = pkg;
          workon = pkg;
        });

      apps = forAllSystems (system: {
        default = {
          type = "app";
          program = "${self.packages.${system}.default}/bin/workon";
        };
      });

      overlays.default = final: _prev: {
        workon = mkPackage final;
      };

      devShells = forAllSystems (system:
        let pkgs = nixpkgs.legacyPackages.${system};
        in {
          default = pkgs.mkShell {
            packages = [ pkgs.go pkgs.git ];
          };
        });
    };
}
