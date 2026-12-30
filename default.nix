# Rebuild on NixOS using the checked-in modules. No Go module download.
{ pkgs ? import <nixpkgs> {} }:
pkgs.buildGoModule {
  pname = "morphwheels";
  version = "0.22.0";
  src = pkgs.lib.cleanSourceWith {
    src = ./.;
    filter = path: type: !(builtins.elem (baseNameOf path) [ "dist" "result" ".git" "evidence" ]);
  };
  # Install only the desktop client. The UI needs a staged setup.run and
  # the separate Windows diagnostics compile to stubs on Linux.
  subPackages = [ "." ];
  vendorHash = null;
  env.CGO_ENABLED = "0";
  buildInputs = [ pkgs.pipewire ];
  nativeBuildInputs = [ pkgs.stdenv.cc pkgs.pkg-config pkgs.makeWrapper ];
  postInstall = ''
    mv $out/bin/gachiduo $out/bin/morphwheels
    mkdir -p $out/share/morphwheels $out/share/applications
    cp -r examples packs THIRD_PARTY_NOTICES.txt LICENSE-GO.txt $out/share/morphwheels/
    cp io.gachiduo.WheelLab.desktop $out/share/applications/
    install -Dm644 ${./brand/MorphWheels.svg} $out/share/icons/hicolor/scalable/apps/morphwheels.svg
    $CXX -O2 -std=gnu++20 ${./voice/linux/pipewire.cpp} $(pkg-config --cflags --libs libpipewire-0.3) -o $out/bin/morphvoice
    wrapProgram "$out/bin/morphwheels" \
      --set GACHIDUO_LAUNCHER "$out/bin/morphwheels" \
      --set-default WEBKIT_DISABLE_DMABUF_RENDERER 1 \
      --prefix PATH : "${pkgs.lib.makeBinPath [ pkgs.xdg-utils pkgs.wl-clipboard pkgs.pipewire ]}" \
      --prefix GST_PLUGIN_SYSTEM_PATH_1_0 : "${pkgs.lib.makeSearchPath "lib/gstreamer-1.0" (with pkgs.gst_all_1; [ gstreamer gst-plugins-base gst-plugins-good ])}" \
      --prefix LD_LIBRARY_PATH : "${pkgs.lib.makeLibraryPath [ pkgs.gtk3 pkgs.gtk-layer-shell pkgs.webkitgtk_4_1 ]}" \
      --prefix XDG_DATA_DIRS : "$out/share:${pkgs.gsettings-desktop-schemas}/share/gsettings-schemas/${pkgs.gsettings-desktop-schemas.name}" \
      --add-flags "-data $out/share/morphwheels"
  '';
  doInstallCheck = true;
  installCheckPhase = ''
    runHook preInstallCheck
    for tool in ui perf setupcheck; do
      test ! -e "$out/bin/$tool"
    done
    "$out/bin/morphwheels" -selftest
    rc=0
    "$out/bin/morphvoice" </dev/null || rc=$?
    test "$rc" = 2
    runHook postInstallCheck
  '';
  meta = {
    description = "Native wheel overlay and soundboard for Dota 2";
    mainProgram = "morphwheels";
    platforms = [ "x86_64-linux" ];
  };
}

