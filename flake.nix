{
  description = "Modkeeper development shell";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
  };

  outputs = { nixpkgs, ... }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" ];
      shells = system:
        let
          pkgs = import nixpkgs {
            inherit system;
          };
          # MyGo 1.0 uses Pango to shape text in both Tester and native windows.
          headlessTestLibs = with pkgs; [
            cairo
            dbus
            fontconfig
            glib
            gtk4
            openssl
            pango
          ];
          desktopLibs = headlessTestLibs ++ [ pkgs.vulkan-loader ];
          goPackages = [ pkgs.go pkgs.go-task pkgs.xvfb-run ];
          basePackages = [ pkgs.bun ] ++ desktopLibs ++ goPackages;
          commonHook = ''
            export MYGO_HEADLESS_TEST_LD_LIBRARY_PATH="${pkgs.lib.makeLibraryPath headlessTestLibs}"
            export LD_LIBRARY_PATH="${pkgs.lib.makeLibraryPath desktopLibs}:$LD_LIBRARY_PATH"
            export __EGL_VENDOR_LIBRARY_DIRS="''${__EGL_VENDOR_LIBRARY_DIRS:-${pkgs.mesa}/share/glvnd/egl_vendor.d}"
            export XDG_DATA_DIRS="${pkgs.gtk4}/share/gsettings-schemas/${pkgs.gtk4.name}:${pkgs.gsettings-desktop-schemas}/share/gsettings-schemas/${pkgs.gsettings-desktop-schemas.name}:$XDG_DATA_DIRS"
            export GIO_MODULE_DIR="${pkgs.glib-networking}/lib/gio/modules/"
          '';
          e2ePackages = basePackages ++ (with pkgs; [
            imagemagick
            xclip
            xdpyinfo
            xdotool
            xprop
            xvfb
          ]);
          e2eHook = commonHook + ''
            export LD_LIBRARY_PATH="${pkgs.libx11}/lib:$LD_LIBRARY_PATH"
            export DISPLAY="''${DISPLAY:-:99}"
            export FONTCONFIG_FILE="''${FONTCONFIG_FILE:-${
              pkgs.makeFontsConf {
                fontDirectories = with pkgs; [ dejavu_fonts liberation_ttf ];
              }
            }}"
          '';
        in
        {
          default = pkgs.mkShell {
            packages = basePackages;
            shellHook = commonHook;
          };

          ui-review = pkgs.mkShell {
            packages = [ pkgs.go ];
            shellHook = ''
              export CGO_ENABLED=0
              export LD_LIBRARY_PATH="${pkgs.lib.makeLibraryPath (with pkgs; [ glib pango cairo fontconfig ])}"
              export FONTCONFIG_FILE="${pkgs.makeFontsConf { fontDirectories = [ pkgs.dejavu_fonts ]; }}"
            '';
          };

          windows-release = pkgs.mkShell {
            packages = basePackages ++ [ pkgs.nsis ];
            shellHook = commonHook;
          };

          e2e = pkgs.mkShell {
            packages = e2ePackages;
            shellHook = e2eHook;
          };

        };
    in
    {
      devShells = nixpkgs.lib.genAttrs systems shells;
    };
}
