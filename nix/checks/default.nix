# The repository's checks beside the image's tests: the Go tests and vet, the format of the Go
# and Nix code, and that go.mod and flake.lock pin the same chalkos. The frozen reference tree is left out of all of them.
{
  pkgs,
  chalknos,
  outPath,
}:
{
  go-test = chalknos.overrideAttrs {
    pname = "chalknos-go-test";
    buildPhase = ''
      runHook preBuild
      go vet ./...
      go test ./...
      runHook postBuild
    '';
    installPhase = "touch $out";
    doCheck = false;
  };

  lint =
    pkgs.runCommand "chalknos-lint"
      {
        nativeBuildInputs = [
          pkgs.chalkos.go
          pkgs.nixfmt
          pkgs.deadnix
          pkgs.jq
        ];
      }
      ''
        cd ${outPath}
        unformatted=$(gofmt -l cmd pkg test)
        if [ -n "$unformatted" ]; then
          echo "error: gofmt would change these files:" >&2
          echo "$unformatted" >&2
          exit 1
        fi
        # go.mod requires the chalkos that flake.lock pins: the commit of a pseudo-version, or the
        # tag the flake's input names.
        want=$(grep -oP 'github.com/chalkos-dev/chalkos \Kv\S+' go.mod)
        rev=$(jq -r .nodes.chalkos.locked.rev flake.lock)
        ref=$(jq -r '.nodes.chalkos.original.ref // .nodes.chalkos.original.rev' flake.lock)
        case $want in
          *-*-*) [ "''${rev:0:12}" = "''${want##*-}" ] ;;
          *) [ "$ref" = "$want" ] ;;
        esac || {
          echo "error: go.mod requires chalkos $want, but flake.lock pins $rev ($ref); move both together" >&2
          exit 1
        }
        nix=$(find . -path ./frozen -prune -o -name '*.nix' -print)
        nixfmt --check $nix
        deadnix --fail $nix
        touch $out
      '';
}
