{
  description = "MorphWheels native wheel overlay and soundboard for Dota 2";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
  };

  outputs =
    { self, nixpkgs }:
    let
      system = "x86_64-linux";
      pkgs = nixpkgs.legacyPackages.${system};
      morphwheels = import ./default.nix { inherit pkgs; };
    in
    {
      packages.${system} = {
        default = morphwheels;
        inherit morphwheels;
      };

      apps.${system}.default = {
        type = "app";
        program = "${morphwheels}/bin/morphwheels";
        meta = morphwheels.meta;
      };

      checks.${system}.default = morphwheels;

      overlays.default = final: _prev: {
        morphwheels = import ./default.nix { pkgs = final; };
      };

      homeManagerModules = {
        default = self.homeManagerModules.morphwheels;
        morphwheels =
          {
            config,
            lib,
            pkgs,
            ...
          }:
          let
            cfg = config.programs.morphwheels;
            defaultPkg = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
          in
          {
            options.programs.morphwheels = {
              enable = lib.mkEnableOption "MorphWheels";

              package = lib.mkOption {
                type = lib.types.package;
                default = defaultPkg;
                defaultText = lib.literalExpression "inputs.morphwheels.packages.\${pkgs.stdenv.hostPlatform.system}.default";
                description = "The MorphWheels package to install.";
              };

              systemd.enable = lib.mkEnableOption "MorphWheels background systemd user service";

              extraArgs = lib.mkOption {
                type = lib.types.listOf lib.types.str;
                default = [ ];
                example = [
                  "-dota-keys"
                  "/home/user/.local/share/Steam/userdata/123456/570/remote/cfg/dotakeys_personal.lst"
                ];
                description = "Extra command-line arguments passed to morphwheels in the systemd user service.";
              };
            };

            config = lib.mkIf cfg.enable {
              home.packages = [ cfg.package ];

              systemd.user.services.morphwheels = lib.mkIf cfg.systemd.enable {
                Unit = {
                  Description = "MorphWheels background overlay and editor server";
                  After = [
                    "graphical-session.target"
                    "pipewire.service"
                    "pipewire-pulse.service"
                    "wireplumber.service"
                  ];
                  PartOf = [ "graphical-session.target" ];
                };

                Service = {
                  ExecStart = "${lib.getExe' cfg.package "morphwheels"} -background${
                    lib.optionalString (cfg.extraArgs != [ ]) " ${lib.escapeShellArgs cfg.extraArgs}"
                  }";
                  Restart = "on-failure";
                  RestartSec = 5;
                };

                Install = {
                  WantedBy = [ "graphical-session.target" ];
                };
              };
            };
          };
      };

      devShells.${system}.default = pkgs.mkShell {
        packages = with pkgs; [
          go
          pkg-config
          pipewire
          gtk3
          gtk-layer-shell
          webkitgtk_4_1
          wl-clipboard
          xdg-utils
        ];

        LD_LIBRARY_PATH = pkgs.lib.makeLibraryPath [
          pkgs.gtk3
          pkgs.gtk-layer-shell
          pkgs.webkitgtk_4_1
        ];
        WEBKIT_DISABLE_DMABUF_RENDERER = "1";
      };
    };
}
