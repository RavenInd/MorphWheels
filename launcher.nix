# Adapt the supplied x86-64 ELF to NixOS without installing Go.
{ pkgs ? import <nixpkgs> {} }:
pkgs.stdenv.mkDerivation {
  pname = "morphwheels-launcher";
  version = "0.22.0";
  dontUnpack = true;
  buildInputs = [ pkgs.pipewire ];
  nativeBuildInputs = [ pkgs.stdenv.cc pkgs.pkg-config pkgs.makeWrapper pkgs.patchelf ];
  installPhase = ''
    mkdir -p $out/bin $out/share/applications $out/share/morphwheels
    install -m 0644 ${./THIRD_PARTY_NOTICES.txt} $out/share/morphwheels/THIRD_PARTY_NOTICES.txt
    install -m 0644 ${./LICENSE-GO.txt} $out/share/morphwheels/LICENSE-GO.txt
    install -m 0755 ${./morphwheels} $out/bin/morphwheels
    install -m 0644 ${./io.gachiduo.WheelLab.desktop} $out/share/applications/
    patchelf --set-interpreter ${pkgs.stdenv.cc.bintools.dynamicLinker} \
      --set-rpath "${pkgs.lib.makeLibraryPath [ pkgs.glibc ]}" $out/bin/morphwheels
    install -Dm644 ${./brand/MorphWheels.svg} $out/share/icons/hicolor/scalable/apps/morphwheels.svg
    $CXX -O2 -std=gnu++20 ${./voice/linux/pipewire.cpp} $(pkg-config --cflags --libs libpipewire-0.3) -o $out/bin/morphvoice
    wrapProgram $out/bin/morphwheels \
      --set GACHIDUO_LAUNCHER "$out/bin/morphwheels" \
      --set-default WEBKIT_DISABLE_DMABUF_RENDERER 1 \
      --prefix PATH : "${pkgs.lib.makeBinPath [ pkgs.xdg-utils pkgs.wl-clipboard pkgs.pipewire ]}" \
      --prefix GST_PLUGIN_SYSTEM_PATH_1_0 : "${pkgs.lib.makeSearchPath "lib/gstreamer-1.0" (with pkgs.gst_all_1; [ gstreamer gst-plugins-base gst-plugins-good ])}" \
      --prefix LD_LIBRARY_PATH : "${pkgs.lib.makeLibraryPath [ pkgs.gtk3 pkgs.gtk-layer-shell pkgs.webkitgtk_4_1 ]}" \
      --prefix XDG_DATA_DIRS : "$out/share:${pkgs.gsettings-desktop-schemas}/share/gsettings-schemas/${pkgs.gsettings-desktop-schemas.name}"
  '';
  meta.platforms = [ "x86_64-linux" ];
}
