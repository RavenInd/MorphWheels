# MorphWheels for NixOS and Hyprland

Build on x86_64 Linux with Go 1.25+, Python 3, GNU tar, xz, pkg-config, C++20 and the PipeWire development headers. Run `bash installer/nixos/build.sh` from a clean checkout. Share the executable in `dist/MorphWheels-Setup-NixOS.tar.gz`. The separate `dist/MorphWheels-NixOS.run` backend is embedded at build time and is only needed separately for command-line testing. The build bundles the two executables, packs, icon, notices, Nix packaging expression and shortcut helper. The payload digest checks for transfer errors. It does not authenticate the publisher.

## Source package and graphical installer

From the checked-out release revision use `nix build .` or `nix-build default.nix`. The app derivation builds the root Go command and morphvoice only. Installation checks reject packaged ui, perf or setupcheck stubs. The graphical setup program is built separately using `build.sh` because it requires a verified embedded archive. Use `nix run .` to test a local flake checkout. If using a remote input, pin a commit from the release branch and refresh the lock file.

### Graphical installer

Extract the tarball into a writable home directory and launch MorphWheels-Setup in the file manager. If the extraction tool discarded the execute bit, enable it in file properties. The statically linked x86_64 Go executable talks directly to the active Wayland compositor via wl_shm and xdg-shell. No GUI library download is needed to display the setup screen. It stages a private copy of the embedded backend for the selected operation. Bash and Nix run as the current user. Close games and MorphWheels before installing or upgrading. Steam can stay open. On install the backend selects a unique Dota profile under Steam userdata, or asks the user to choose an account ID. It uses the existing VDF parser and rollback journal for app 570. The client is never made part of Steam's launch command. When an edit is needed, setup checks the running Steam client against the selected installation and requests a normal shutdown through the native or Flatpak launcher. It waits up to 40 seconds for exit and a quiet interval before re-reading the VDF. It attempts to restore a client it closed even if saving fails. No signals are sent to the client. If the game guard fires, quit the game before retrying. If the launcher cannot be identified, close Steam manually and retry. Complex commands such as those with %command% are preserved for manual editing. A previously installed build without auto-v1 can be upgraded with the new wizard.

With an existing managed installation, `--status` returns `MW_PACKAGE=different` when the selected payload digest differs from the embedded one. The wizard offers an explicit switch to the bundled build or a launch of the current one. Digest comparison does not establish version ordering. Quit the running client through its menu before updating. The installer checks the installed executable identities under `/proc` before staging and again before switching builds. This check is best effort.

The wizard uses a separate unwrapped entry to the same executable to avoid passing its GTK and library settings to Steam. Setup reports a confirmed process start or a manual recovery message. Process detection is best effort. The presence of a process does not prove that account login or downloads have resumed. Status queries and removal never trigger a Steam restart.

Login startup uses the XDG autostart entry and a systemd user service wanted by hyprland-session.target, with the stable per-user launcher and -background. The local client already enforces single-instance startup. No compositor configuration is edited. Switching off login startup in the client removes the managed entries and records the opt-out for future repairs. Sessions that start neither mechanism need a manual launch. Test with a real login before claiming support for a particular setup.

Test mouse actions and Tab plus Enter. Check that reopening setup shows the management screen, the diagnostics and key helper work while the app is running, and cancelling removal preserves the installed files. Confirm removal and test the home directory again. Run `go test -race ./installer/nixos/ui` before packaging. To rebuild the graphical shell over a validated backend use `bash installer/nixos/gui.sh dist/MorphWheels-NixOS.run dist`. Include the PDF next to the executable when preparing the tester bundle.

## Verify a build

On NixOS, use a separate unprivileged test account. The first install needs nix-build and internet access for missing runtime dependencies. The installer prefers the user's nixpkgs and uses a pinned fallback when unavailable. The app stays in the Nix store under an indirect GC root in the user's state directory.

```sh
bash ./MorphWheels-NixOS.run --verify
bash ./MorphWheels-NixOS.run --no-launch
bash ./MorphWheels-NixOS.run --check
bash ./MorphWheels-NixOS.run --start
```

Allow GlobalShortcuts and select the «Кор» pack. If the portal hasn't assigned the keys, run `bash ./MorphWheels-NixOS.run --keys` while the app is open. This requests session-only shortcuts for F10, F11, F8 and, if a voice wheel uses that key, F7 and skips keys already bound in Hyprland. Reordered wheels retain their action IDs. The helper skips disabled and remapped keys. Reloading the compositor configuration discards temporary bindings.

Use `--status` to inspect both integrations and `--configure` to retry with Steam closed. For the in-game check, verify that Dota 2 has exactly one `-gamestateintegration` in Steam. Use a private lobby, pick a hero, and test both chats, center cancellation, loss of focus, and a voice clip heard by a second player. Check the physical microphone before and after the clip. A local preview cannot confirm the audio reaching teammates.

The incoming package validates and migrates the library before the current package link changes. If that fails, correct the library error and rerun the installer.

Exit Steam and close the client and game before running `bash ./MorphWheels-NixOS.run --uninstall`. If the library cannot be prepared, cancel or use the explicit `--uninstall-keep-library` option to preserve both files unchanged. Check that the launcher and managed GSI file are gone and user settings and unrelated files remain. The installer only restores the Steam launch value if it still matches the one it wrote. A preexisting flag or later user edits must survive removal.

## Offline PipeWire test

Run from the repository root on Linux with GCC, GNU ld and PipeWire headers. The linker replaces only the DSP buffer accessor for a test of the production callbacks. No microphone or server is used. Repeat the in-game check above on hardware.

```sh
g++ -std=gnu++20 -O1 -Wall -Wextra -Werror -g -fsanitize=address,undefined \
  -fno-sanitize-recover=all -no-pie voice/linux/tests/offline.cpp \
  $(pkg-config --cflags --libs libpipewire-0.3) \
  -Wl,--wrap=pw_filter_get_dsp_buffer -o ./morphvoice-test
./morphvoice-test
```
