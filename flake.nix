{
  description = "GopherTube - a minimal terminal YouTube client";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs = { self, nixpkgs, flake-utils }:
    flake-utils.lib.eachDefaultSystem (system:
      let
        pkgs = nixpkgs.legacyPackages.${system};

        # Updated by the release workflow.
        version = "3.0.0";

        # Programs gophertube shells out to at runtime.
        runtimeDeps = with pkgs; [ fzf chafa gawk mpv yt-dlp ffmpeg ];

        gophertube = pkgs.buildGoModule {
          pname = "gophertube";
          inherit version;
          src = pkgs.lib.cleanSource ./.;

          # Updated by the release workflow.
          vendorHash = "sha256-p1bL2ZQbeTCf18b19vBbTucU79bx9aB2Y+kWsGTKx5c=";

          env.CGO_ENABLED = "0";
          ldflags = [
            "-s"
            "-w"
            "-X github.com/krishnassh/gophertube/internal/cli.VERSION=${version}"
          ];

          nativeBuildInputs = [ pkgs.makeWrapper pkgs.installShellFiles ];

          postInstall = ''
            wrapProgram $out/bin/gophertube \
              --prefix PATH : ${pkgs.lib.makeBinPath runtimeDeps}
            installManPage man/gophertube.1
            install -Dm644 config/gophertube.toml \
              $out/share/doc/gophertube/gophertube.toml.example
          '';

          meta = {
            description = "Minimal terminal YouTube client";
            homepage = "https://github.com/KrishnaSSH/GopherTube";
            license = pkgs.lib.licenses.gpl3Only;
            mainProgram = "gophertube";
            platforms = pkgs.lib.platforms.unix;
          };
        };
      in
      {
        packages.default = gophertube;
        packages.gophertube = gophertube;

        apps.default = flake-utils.lib.mkApp { drv = gophertube; };

        devShells.default = pkgs.mkShell {
          packages = [ pkgs.go pkgs.gopls ] ++ runtimeDeps;
        };

        formatter = pkgs.nixpkgs-fmt;
      });
}
