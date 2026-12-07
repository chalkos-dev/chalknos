{
  description = "A chalknos router and a client on its LAN that chalklab runs on this machine";

  # chalknos pins the chalkos whose tools and lib build and run the lab.
  inputs.chalknos.url = "github:chalkos-dev/chalknos/v0.5.0"; # x-release-please-version

  outputs =
    { self, chalknos, ... }:
    let
      inherit (chalknos.inputs) chalkos;
      system = "x86_64-linux";
      pkgs = chalkos.inputs.nixpkgs.legacyPackages.${system};
      # The lab's images: the router's, with chalknos's router flavor, and the client's, a node
      # without a flavor that stands for a machine on the LAN. Both carry the OS CA of
      # secrets.pub.json, the public part of the secrets chalkctl gen secrets writes, so in
      # maintenance mode they accept only the fleet's clients.
      images = chalkos.lib.mkImages {
        osCA = ./secrets.pub.json;
        # The commit the images are built from, which chalkctl shows beside an image's root hash.
        revision = self.rev or self.dirtyRev or null;
        images = [
          {
            name = "router-kvm";
            platform = "kvm";
            modules = [ chalknos.nixosModules.router ];
          }
          {
            name = "client-kvm";
            platform = "kvm";
          }
        ];
      };
    in
    {
      # nix build .#<image> -o images/<image>: the images where the fleet documents, chalkos.yaml,
      # point.
      packages.${system} = {
        inherit (images) router-kvm client-kvm;
      };

      # The images' evaluated NixOS systems, whose build outputs build on their own, such as an
      # image's schemas:
      # nix build .#nixosConfigurations.router-kvm.config.system.build.chalkosSchemas
      nixosConfigurations = chalkos.lib.nixosOf images;

      # nix flake check: the images' tests, chalkos.tests.
      checks.${system} = chalkos.lib.testsOf images;

      # nix develop: chalklab and chalkctl of the chalkos that chalknos pins.
      devShells.${system}.default = pkgs.mkShellNoCC {
        packages = [
          chalkos.packages.${system}.chalklab
          chalkos.packages.${system}.chalkctl
        ];
      };
    };
}
