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
          # Keep Pango off Go's headless Tester path. These tests use MyGo's
          # fallback metrics; this does not validate native Pango geometry.
          headlessTestLibs = with pkgs; [
            dbus
            glib
            gtk3
            libsoup_3
            openssl
            webkitgtk_4_1
            webkitgtk_6_0
          ];
          # Native UI rendering uses Pango, alongside the headless Tester's
          # other runtime libraries.
          webviewLibs = headlessTestLibs ++ [ pkgs.pango ];
          # wails3 bundles its own go-task, but the Taskfile entry points are
          # also run directly from the shell, which needs the CLI.
          goPackages = [ pkgs.go pkgs.go-task pkgs.wails3 pkgs.xvfb-run ];
          # curl: the Taskfile readiness polls and the CI server smoke test use
          # it, and the dev shell must not depend on a host-provided curl.
          # Vitest's fork workers require Node rather than Bun's Node compatibility.
          basePackages = [ pkgs.bun pkgs.nodejs pkgs.curl ] ++ webviewLibs ++ goPackages;
          # Keep the Nix Chromium wrapper's library setup, but allow CI to point
          # CHROME_DEVEL_SANDBOX at a helper on a host mount that permits exec.
          chromiumRuntimeSandbox = pkgs.runCommand "chromium-runtime-sandbox-wrapper" {
            nativeBuildInputs = [ pkgs.gnused ];
          } ''
            mkdir -p "$out/bin"
            sed 's|/run/wrappers/bin/__chromium-suid-sandbox|''${CHROMIUM_SUID_SANDBOX_RUNTIME:-/run/wrappers/bin/__chromium-suid-sandbox}|g' \
              ${pkgs.chromium}/bin/chromium > "$out/bin/chromium"
            chmod 0755 "$out/bin/chromium"
          '';
          webviewHook = ''
            export MYGO_HEADLESS_TEST_LD_LIBRARY_PATH="${pkgs.lib.makeLibraryPath headlessTestLibs}"
            export LD_LIBRARY_PATH="${pkgs.lib.makeLibraryPath webviewLibs}:$LD_LIBRARY_PATH"
            export __EGL_VENDOR_LIBRARY_DIRS="''${__EGL_VENDOR_LIBRARY_DIRS:-${pkgs.mesa}/share/glvnd/egl_vendor.d}"
            export XDG_DATA_DIRS="${pkgs.gtk3}/share/gsettings-schemas/${pkgs.gtk3.name}:${pkgs.gsettings-desktop-schemas}/share/gsettings-schemas/${pkgs.gsettings-desktop-schemas.name}:$XDG_DATA_DIRS"
            export GIO_MODULE_DIR="${pkgs.glib-networking}/lib/gio/modules/"
            export WEBKIT_DISABLE_COMPOSITING_MODE=1
          '';
          commonHook = webviewHook;
          e2ePackages = basePackages ++ (with pkgs; [
            acl
            chromium
            imagemagick
            xdpyinfo
            xdotool
            xprop
            xvfb
          ]) ++ [ chromiumRuntimeSandbox ];
          e2eHook = commonHook + ''
            export LD_LIBRARY_PATH="${pkgs.libx11}/lib:$LD_LIBRARY_PATH"
            export PATH="${chromiumRuntimeSandbox}/bin:$PATH"
            export PLAYWRIGHT_FIREFOX_EXECUTABLE="''${PLAYWRIGHT_FIREFOX_EXECUTABLE:-${pkgs.firefox}/bin/firefox}"
            export PLAYWRIGHT_CHROMIUM_EXECUTABLE="''${PLAYWRIGHT_CHROMIUM_EXECUTABLE:-${chromiumRuntimeSandbox}/bin/chromium}"
            export CHROMIUM_SUID_SANDBOX="${pkgs.chromium.sandbox}/bin/${pkgs.chromium.sandboxExecutableName}"
            export CHROMIUM_SUID_SETACL="${pkgs.acl}/bin/setfacl"
            export DISPLAY="''${DISPLAY:-:99}"
            export FONTCONFIG_FILE="''${FONTCONFIG_FILE:-${
              pkgs.makeFontsConf {
                fontDirectories = with pkgs; [ dejavu_fonts liberation_ttf ];
              }
            }}"
          '';
          wslGpuChromium = pkgs.writeShellScript "chromium-wsl-gpu" ''
            exec ${pkgs.chromium}/bin/chromium --ozone-platform=x11 --use-gl=angle --use-angle=gl "$@"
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

          e2e-wsl-gpu = pkgs.mkShell {
            packages = e2ePackages;
            shellHook = e2eHook + ''
              export GALLIUM_DRIVER=d3d12
              export LD_LIBRARY_PATH="/run/opengl-driver/lib:/usr/lib/wsl/lib:$LD_LIBRARY_PATH"
              export __EGL_VENDOR_LIBRARY_DIRS=/run/opengl-driver/share/glvnd/egl_vendor.d
              unset WAYLAND_DISPLAY
              export PLAYWRIGHT_CHROMIUM_EXECUTABLE=${wslGpuChromium}
            '';
          };

        };
    in
    {
      devShells = nixpkgs.lib.genAttrs systems shells;
    };
}
