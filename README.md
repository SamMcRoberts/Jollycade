# Jollycade

A fast game menu for arcade cabinets running Windows: a replacement for the stock menu on a **Polycade**, and a menu of its own on any other PC cabinet. It is a single program, `Jollycade.exe`. It starts in seconds, and is driven entirely from the control panel.

Not affiliated with, endorsed by, or supported by Polycade. Use it at your own risk.

## What it does

- Plays the ROMs you already have through RetroArch, MAME and OpenBOR, plus installed Steam, Xbox app and GOG games
- Apple II and IIGS disks through MAME, with the stick as the joystick and a resume point for each game
- PlayStation 2, PlayStation 3 and Nintendo Switch games through PCSX2, RPCS3 and Eden, each downloaded from its own project when you have games for it, with controllers set up at every start and the same pause menu
- A Nintendo Switch Pro Controller works the menus and Switch games over Bluetooth, and is paired again from the cabinet when it loses its link
- Save states that work: 4 slots per game, resume on exit, load from the game page
- Hides duplicate ROMs (regional copies, revisions, betas) without deleting anything
- Menus, search, favorites, recents and settings all work from the stick and buttons
- Attract mode: an idle cabinet scrolls through random games with their videos and artwork
- Marquee display support: on cabinets with a second screen, it shows the marquee of the game that is up, and Polycade's marquee decal sets the rest of the time
- Five screensavers of its own, drawn by the menu (Warp, Neon Grid, Plasma, Vectors, Bounce), your own screensaver files, game previews, and on a Polycade, Polycade's screensaver gallery with live preview
- Sets itself up for the cabinet at first start: on a Polycade it uses Polycade's gallery, marquee sets, logos and tune. On any other PC it uses none of them, contacts no Polycade server and does not mention Polycade
- Menu tones, system pictures, control panel tester, button layout editing, emulator resets
- Collections by players and genre, a random pick, hide games and systems, mark games beaten, play time
- A stick-code lock for kids and guests, a controls card and manual viewer on the pause menu
- Artwork from several places: your own Art Folder, art beside the ROMs, Polycade's own, and box art fetched as you browse
- Find Missing Art: looks up missing marquees and tile pictures on SteamGridDB with your own free key, and optionally in Artcade, a collection shared by Polycade owners. It runs in the background and picks up where it left off after a restart
- Choose Art: on any game's page, see every tile picture, marquee and bezel available for it and pick the one you want
- Guidebooks: on any game's page, look the game up in the manual collections on the Internet Archive, read what it finds, and save one. From then on the page and the pause menu offer Read Guidebook
- Cabinet Lights: sets the LED strip on the back of the cabinet (on and off, color, brightness, effects) over Bluetooth, in place of the Lotus Lantern or Magic Lantern phone app
- CRT look, RetroAchievements, trackball and spinner navigation
- Updates itself: a weekly check, a notice when a new version is out, one button to install it
- One exe, no installer, no account, no telemetry

It ships with **no games, no BIOS files and no emulators**.

## Install

1. Download the zip from `release/`, unzip it, run `Jollycade.exe`. The exe is not code-signed, so Windows SmartScreen will warn: "More info", then "Run anyway".
2. Follow the setup screens with the stick and the A button.

Jollycade looks at the PC on its first start and sets itself up one of two ways:

- **On a Polycade**, it copies the RetroArch and MAME that Polycade already installed, so it works before anything is downloaded, and uses Polycade's screensaver gallery, marquee sets, logos and menu tune. Polycade's own software is not modified and keeps working.
- **On any other Windows PC cabinet**, it needs nothing of Polycade's. Setup asks for your ROM folder and offers to download RetroArch, MAME and OpenBOR from their own projects. Screensavers, menu sounds and system tiles are Jollycade's own.

Full user guide: [README.txt](README.txt).

## Build

See [docs/BUILDING.md](docs/BUILDING.md). Short version, from any OS with Go 1.24 or newer:

```
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-H windowsgui -s -w" -o Jollycade.exe .
```

## Caveats

Read [docs/CAVEATS.md](docs/CAVEATS.md) before relying on this. The big ones:

- Run on **two** Polycade cabinets so far: the author's, where most features have been used, and a contributor's. Other Polycade models, software versions and control panels are untested.
- **Never run on a real PC cabinet without Polycade.** That setup has only been run as a clean install of the development build on Linux, through a headless browser. See [docs/CAVEATS.md](docs/CAVEATS.md).
- Some features have still only met automated tests and stand-ins, not real hardware. The caveats file lists which.
- The screensaver gallery depends on a Polycade server that could change or disappear.
- BIOS files are yours to supply.

## Licence

MIT. See [LICENSE.txt](LICENSE.txt), which also lists the third-party components compiled into the exe.
