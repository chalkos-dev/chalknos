# Traffic shaping on images whose chalkos.router.shaper.enable is true, the default: a Shaper
# document puts CAKE on an uplink in both directions, upload on the link and download on its IFB
# device, to which the link's ingress redirects what arrives on it.
{
  chalkosLib,
  config,
  lib,
  refusalTests,
  routerTypes,
  ...
}:
let
  cfg = config.chalkos.router.shaper;
  kinds = import ./kinds.nix { inherit chalkosLib lib routerTypes; };
in
{
  options.chalkos.router.shaper.enable = lib.mkOption {
    type = lib.types.bool;
    default = true;
    description = "Whether the image shapes uplinks with CAKE and accepts the kinds ${lib.concatStringsSep ", " (lib.attrNames kinds)}.";
  };

  config = lib.mkIf cfg.enable {
    chalkos.kinds = kinds;
    chalkos.tests = refusalTests "shaper" ./tests/refusals.json;
  };
}
