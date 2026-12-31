# Jollycade

A fast game menu for arcade cabinets running Windows: a replacement for the stock menu on a **Polycade**, and a menu of its own on any other PC cabinet. It is a single program, `Jollycade.exe`. It starts in seconds, and is driven entirely from the control panel.

Not affiliated with, endorsed by, or supported by Polycade. Use it at your own risk.

## What it does

- Plays the ROMs you already have across 61 systems through RetroArch, MAME and OpenBOR (the full list is under Systems below), plus installed Steam, Xbox app and GOG games
- Apple II and IIGS disks through MAME, with the stick as the joystick and a resume point for each game
- PlayStation 2, PlayStation 3 and Nintendo Switch games through PCSX2, RPCS3 and Eden, each downloaded from its own project when you have games for it, with controllers set up at every start and the same pause menu. PS2 games get save states and resume
- What It Needs: a system waiting on a BIOS, system software or keys names the exact file, what it is and the folder it goes in, with a button that opens that folder
- Switch Game Detail: reads the PC's processor and graphics and sets Eden to suit (fastest, fast, balanced or sharp), and the owner can turn it up or down
- Controllers: arcade panels and Xbox-style pads work everywhere. A Nintendo Switch Pro Controller works the menus and Switch games over Bluetooth, and is paired again from the cabinet when it loses its link. The Polycade Yoke works the menus
- Save states that work: 4 slots per game, resume on exit, load from the game page
- Hides duplicate ROMs (regional copies, revisions, betas) without deleting anything
- Menus, search, favorites, recents and settings all work from the stick and buttons. On a keyboard, Shift and a letter jumps to that letter
- Attract mode: an idle cabinet scrolls through random games with their videos and artwork
- Marquee display support: on cabinets with a second screen, it shows the marquee of the game that is up, filling the display, and between games the Jollycade sign or, on a Polycade, one of Polycade's marquee decal sets
- Five screensavers of its own, drawn by the menu (Warp, Neon Grid, Plasma, Vectors, Bounce), your own screensaver files, game previews, and on a Polycade, Polycade's screensaver gallery with live preview
- Sets itself up for the cabinet at first start: on a Polycade it uses Polycade's gallery, marquee sets, logos and tune. On any other PC it uses none of them, contacts no Polycade server and does not mention Polycade
- Menu tones, system pictures, control panel tester, button layout editing, emulator resets
- Controllers: arcade games listed by the controller they suit (4-way, 8-way and dual joysticks, flight stick, spinner, trackball, yoke, buttons only). With Match My Controller on, plugging in a Polycade Yoke, TeeOff, SpinFlight or joystick panel leaves only the games for what is plugged in
- Collections by players and genre, a random pick, hide games and systems, mark games beaten, play time
- A stick-code lock for kids and guests, a controls card and manual viewer on the pause menu
- Artwork from several places: your own Art Folder, art beside the ROMs, Polycade's own on a Polycade, and box art fetched as you browse
- Moving Tiles: game tiles can play moving art from your Art Folder or a game's preview clip. Off unless you turn it on
- Find Missing Art: looks up missing marquees and tile pictures on SteamGridDB with your own free key, and optionally in Artcade, a collection shared by Polycade owners. It runs in the background and picks up where it left off after a restart
- Choose Art: on any game's page, see every tile picture, marquee and bezel available for it and pick the one you want
- Guidebooks: on any game's page, look the game up in the manual collections on the Internet Archive, read what it finds, and save one. From then on the page and the pause menu offer Read Guidebook
- Cabinet Lights: sets the LED strip on the back of the cabinet (on and off, color, brightness, effects) over Bluetooth, in place of the Lotus Lantern or Magic Lantern phone app
- CRT look, RetroAchievements, trackball and spinner navigation
- Settings with several choices open a list that says what each one does
- Updates itself: a weekly check, a notice when a new version is out, one button to install it
- One exe, no installer, no account, no telemetry

It ships with **no games, no BIOS files and no emulators**. The exe is the menu. Emulators are downloaded on the PC, from their own projects, as described next.

## What it downloads, and from where

No emulator is downloaded until you say so: first-run setup asks "Download Emulators?", and Settings > Emulators > Update Emulators does the same later. On a Polycade, RetroArch and MAME are copied from Polycade's install first, so nothing needs downloading to start playing.

| What | Which version | From | When |
|---|---|---|---|
| RetroArch | 1.22.2 stable | `buildbot.libretro.com` | When that version is not already there |
| RetroArch cores | Current nightly build of each | `buildbot.libretro.com` | One core for each system you have games for, if it is missing |
| MAME | The newest official release | `mamedev/mame` on GitHub | Only when there is no MAME yet. Never updated after that, because ROM sets are tied to a MAME version |
| OpenBOR | The newest release | `DCurrent/openbor` on GitHub | Only when it is missing |
| PCSX2 (PlayStation 2) | The release marked latest (stable) | `PCSX2/pcsx2` on GitHub | Only when the library has PS2 games |
| RPCS3 (PlayStation 3) | The release marked latest | `RPCS3/rpcs3-binaries-win` on GitHub | Only when the library has PS3 games |
| Eden (Nintendo Switch) | The newest stable release | `git.eden-emu.dev`, Eden's own server | Only when the library has Switch games |
| CRT shaders | libretro's slang and glsl shader packs | `buildbot.libretro.com` | With Update Emulators |
| 7-Zip's small extractor (`7zr.exe`) | Current | `7-zip.org` | Only when the PC has no 7-Zip, to unpack the above |

Never downloaded, by anyone but you: games, a PS2 BIOS, Switch keys or firmware, and every other console BIOS. The PlayStation 3 system software is a file Sony publishes, and you fetch it yourself. What It Needs says which file goes where.

Other things Jollycade fetches, each only when its feature is used:

- Its own updates: a weekly check of `release/latest.json` in this repository, and the zip when you choose Update
- Box art, when Download Box Art is on: console covers from the libretro thumbnail collection on GitHub, and Steam's own header pictures for Steam games
- Find Missing Art and Choose Art: SteamGridDB with your own free key, and Artcade if you turn it on
- Guidebooks: manuals from the Internet Archive, one at a time, when you ask for one
- On a Polycade only: Polycade's screensaver gallery and marquee decal sets from Polycade's server. These come down on the first run without asking

No account, no telemetry, nothing sent anywhere about you or your library beyond those requests.

## Systems

**RetroArch (54):** Arcade (FinalBurn Neo), Capcom Play System, Neo Geo, Sega NAOMI, Atomiswave, Nintendo (NES), NES Hacks, Famicom Disk System, Super Nintendo (SNES), Nintendo 64, Game Boy, Game Boy Color, Game Boy Advance, Nintendo DS, Virtual Boy, Game & Watch, Sega Genesis, Sega Mega Drive, Mega Drive (Japan), Genesis Hacks, Sega Master System, Sega Game Gear, Sega SG-1000, Sega 32X, Sega CD, Sega Dreamcast, PlayStation, PlayStation Portable, PSP Minis, PC Engine, TurboGrafx-16, SuperGrafx, Neo Geo CD, Neo Geo Pocket, Neo Geo Pocket Color, 3DO, Atari 2600, Atari 5200, Atari 7800, Atari 800, Atari Lynx, Atari ST, Commodore Amiga, Amiga CD32, Commodore 64, Amstrad CPC, Amstrad GX4000, ZX Spectrum, MSX, MSX2, ColecoVision, Intellivision, Odyssey 2, Vectrex

**MAME (3):** Arcade (MAME), Apple II, Apple IIGS

**Their own emulators (4):** OpenBOR, PlayStation 2 (PCSX2), PlayStation 3 (RPCS3), Nintendo Switch (Eden)

**Installed PC games:** Steam, Xbox app, GOG

A system shows up once its ROM folder has games in it. Not every system has been play-tested: see the caveats.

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

- Run on **three** Polycade cabinets so far: the author's, where most features have been used, and two contributors'. Other Polycade models, software versions and control panels are untested.
- **Never run on a real PC cabinet without Polycade.** That setup has only been run as a clean install of the development build on Linux, through a headless browser. See [docs/CAVEATS.md](docs/CAVEATS.md).
- Some features have still only met automated tests and stand-ins, not real hardware. The caveats file lists which.
- PlayStation 2, PlayStation 3 and Switch have had one game each tried, on one PC. PS3 and Switch have no save states. Only Eden follows Game Detail. A Switch Pro Controller does nothing in PS2 and PS3 games, and other non-Xbox pads (DualSense, DualShock 4) are not read at all.
- On a Polycade, the screensaver gallery depends on a Polycade server that could change or disappear.
- BIOS files are yours to supply.

## Licence

MIT. See [LICENSE.txt](LICENSE.txt), which also lists the third-party components compiled into the exe.
