# Modkeeper

Modkeeper is a desktop mod manager for **SPT (Single Player Tarkov)**. It installs mods into a separate library, and it turns mods on and off in your game folder without copying them by hand.

Modkeeper does not install SPT or the game. It works with an SPT installation you already have.

## What it does

- **Keeps mods apart from the game.** Your mods live in a library folder. Modkeeper links or copies only the active mods into the game folder.
- **Runs several libraries.** Use one library for each playthrough or server setup, and switch between them.
- **Installs mods from archives or folders.** Import ZIP, 7z, or an unpacked mod with the same layout.
- **Warns about conflicts.** If two mods change the same file, Modkeeper shows the conflict before it deploys.
- **Protects existing mods.** If an update fails, Modkeeper restores the previous version.
- **Checks the SPT version.** It reads the installed server data to confirm that a mod matches your SPT version.
- **Blocks unsafe changes.** On Windows, Modkeeper does not change mods while the game or server runs.

## Run from source

From the repository root, run `nix develop -c task run`. Inside the shell, use `task run`.

## Get it

Download the file for your system from [Releases](https://github.com/martesi/modkeeper/releases/latest).

### Windows

Run `modkeeper-amd64.exe` (x64) or `modkeeper-arm64.exe` (ARM64) directly.
Version 0.4.0 used setup files instead.

### Linux

Linux x86-64 is supported.

1. Make the file executable.
2. Run it from a desktop session.

The file does not install dependencies or create a shortcut. The native UI needs GTK 4.14 or later. On Debian or Ubuntu, install GTK and the path-opening tools:

```sh
sudo apt install libgtk-4-1 xdg-utils
```

MyGo uses Vulkan when a compatible driver is available and falls back to CPU rendering. `xdg-utils` provides `xdg-open`.

Close the game and the server before you deploy or change mods. On Linux, Modkeeper cannot check whether they run.

## Licenses

Modkeeper is licensed under [GPL-3.0](LICENSE). See [third-party notices](internal/licenses/notices.txt) in the
source or open **Settings → About → Open-source licenses** in the app.
