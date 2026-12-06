{
  description = "chalknos: the router flavor of chalkos, a network OS built from NixOS modules";

  # chalkos pinned to a commit of its main branch, and its nixpkgs, which chalknos's images and
  # programs build with. go.mod requires the same commit; the two move together.
  inputs.chalkos.url = "github:chalkos-dev/chalkos/671140eab63dad04631702fdb395576d359cb862";
  inputs.nixpkgs.follows = "chalkos/nixpkgs";

  outputs =
    {
      self,
      chalkos,
      nixpkgs,
    }:
    let
      system = "x86_64-linux";
      pkgs = nixpkgs.legacyPackages.${system}.extend chalkos.overlays.default;
      chalknos = pkgs.callPackage ./nix/packages/chalknos.nix { };
      # The router image of each platform the flavor is built for.
      images = chalkos.lib.mkImages {
        revision = self.rev or self.dirtyRev or null;
        images = [
          {
            name = "router-kvm";
            platform = "kvm";
            modules = [ self.nixosModules.router ];
          }
        ];
      };
    in
    {
      nixosModules.router = ./modules/router;

      packages.${system} = {
        inherit chalknos;
        inherit (images) router-kvm installer;
      };

      # The image's evaluated NixOS system, whose parts build on their own, such as its schemas:
      # nix build .#nixosConfigurations.router-kvm.config.system.build.chalkosSchemas
      nixosConfigurations = chalkos.lib.nixosOf images;

      # nix flake check: the image's tests, the Go tests and the lint.
      checks.${system} =
        chalkos.lib.testsOf images
        // import ./nix/checks {
          inherit pkgs chalknos;
          inherit (self) outPath;
        };

      devShells.${system}.default = pkgs.mkShell {
        packages = [
          pkgs.chalkos.go
          pkgs.chalkos.go.tools.gopls.latest
          pkgs.nixfmt
          pkgs.deadnix
        ];
      };

      formatter.${system} = pkgs.nixfmt-tree;
    };
}
