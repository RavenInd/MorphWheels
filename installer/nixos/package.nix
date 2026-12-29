# Closed-client payload. Only the two ELF files, data, art and notices enter the store.
{ pkgs ? import <nixpkgs> {} }:
let
  lib = pkgs.lib;
  deps = with pkgs; [ gtk3 gtk-layer-shell webkitgtk_4_1 glib cairo ];
  programs = with pkgs; [ wl-clipboard pipewire xdg-utils jq ];
  gst = with pkgs.gst_all_1; [ gstreamer gst-plugins-base gst-plugins-good ];
  schemas = pkgs.gsettings-desktop-schemas;
in pkgs.stdenvNoCC.mkDerivation {
  pname = "morphwheels";
  version = "0.22.0";
  dontUnpack = true;
  dontStrip = true;
  strictDeps = true;
  nativeBuildInputs = [ pkgs.makeWrapper pkgs.patchelf ];
  installPhase = ''
    runHook preInstall
    mkdir -p "$out/bin" "$out/share/morphwheels" "$out/share/applications"
    touch "$out/share/morphwheels/auto-v1"
    install -m755 ${./morphwheels} "$out/bin/morphwheels"
    install -m755 ${./morphvoice} "$out/bin/morphvoice"
    install -m755 ${./session-keys.sh} "$out/bin/morphwheels-keys"
    ln -s ${pkgs.wl-clipboard}/bin/wl-copy "$out/bin/morphwheels-copy"
    sed -i '1c#!${pkgs.bash}/bin/bash' "$out/bin/morphwheels-keys"
    install -Dm644 ${./mark.svg} "$out/share/icons/hicolor/scalable/apps/morphwheels.svg"
    cp -r ${./packs} "$out/share/morphwheels/packs"
    cp -r ${./examples} "$out/share/morphwheels/examples"
    install -m644 ${./THIRD_PARTY_NOTICES.txt} "$out/share/morphwheels/THIRD_PARTY_NOTICES.txt"
    install -m644 ${./LICENSE-GO.txt} "$out/share/morphwheels/LICENSE-GO.txt"
    patchelf --set-interpreter "${pkgs.stdenv.cc.bintools.dynamicLinker}" \
      --set-rpath "${lib.makeLibraryPath [ pkgs.glibc ]}" "$out/bin/morphwheels"
    patchelf --set-interpreter "${pkgs.stdenv.cc.bintools.dynamicLinker}" \
      --set-rpath "${lib.makeLibraryPath [ pkgs.pipewire pkgs.stdenv.cc.cc.lib pkgs.glibc ]}" "$out/bin/morphvoice"
    # Keep the installer outside the GTK wrapper. Steam must inherit the
    # user's original environment, including the display and library paths.
    ln "$out/bin/morphwheels" "$out/bin/morphwheels-setup"
    wrapProgram "$out/bin/morphwheels" \
      --set GACHIDUO_LAUNCHER "$out/bin/morphwheels" \
      --set GDK_BACKEND wayland \
      --prefix PATH : "${lib.makeBinPath programs}" \
      --prefix GST_PLUGIN_SYSTEM_PATH_1_0 : "${lib.makeSearchPath "lib/gstreamer-1.0" gst}" \
      --prefix LD_LIBRARY_PATH : "${lib.makeLibraryPath deps}" \
      --prefix XDG_DATA_DIRS : "$out/share:${schemas}/share/gsettings-schemas/${schemas.name}"
    wrapProgram "$out/bin/morphwheels-keys" --prefix PATH : "${lib.makeBinPath [pkgs.jq pkgs.coreutils]}"
    cat > "$out/share/applications/io.gachiduo.WheelLab.desktop" <<DESKTOP
    [Desktop Entry]
    Name=MorphWheels
    Comment=Колёса чата и голоса для Dota 2
    Type=Application
    Exec=$out/bin/morphwheels
    Icon=$out/share/icons/hicolor/scalable/apps/morphwheels.svg
    Terminal=false
    Categories=Audio;Utility;
    DESKTOP
    runHook postInstall
  '';
  doInstallCheck = true;
  installCheckPhase = ''
    "$out/bin/morphwheels" -selftest -data "$out/share/morphwheels"
    rc=0
    "$out/bin/morphvoice" </dev/null || rc=$?
    test "$rc" = 2
  '';
  meta.platforms = [ "x86_64-linux" ];
}
