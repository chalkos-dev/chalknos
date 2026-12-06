# The repository's checks beside the image's tests: the Go tests and vet, the format of the Go
# and Nix code, and that go.mod and flake.lock pin the same chalkos. The frozen reference tree is left out of all of them.
{
  pkgs,
  chalknos,
  outPath,
  orchestration,
}:
let
  # A hook table or descriptor as the goldens hold it: store paths, which change with every build,
  # as <store>.
  normalize = ''walk(if type == "string" then gsub("/nix/store/[a-z0-9]{32}-[^/]*"; "<store>") else . end)'';
in
{
  # The router image's hook table and orchestration descriptor, as chalkd and chalkctl read them,
  # against their golden files; regenerate them with
  # nix build .#checks.x86_64-linux.hooks 2>&1 | less, or with the jq of the check.
  hooks =
    pkgs.runCommand "chalknos-hooks-golden"
      {
        nativeBuildInputs = [
          pkgs.jq
          pkgs.diffutils
        ];
      }
      ''
        for f in hooks orchestration; do
          jq -S '${normalize}' ${orchestration}/$f.json >$f.json
          diff -u ${outPath}/modules/router/tests/$f.json $f.json || {
            echo "error: the image's $f.json differs from modules/router/tests/$f.json" >&2
            exit 1
          }
        done
        touch $out
      '';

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
