# Caveats

## Tested on one machine

Everything was developed against a single Polycade cabinet running Polycade software 2.23.2, RetroArch 1.22.2 and MAME 0.275. Other Polycade models, other Polycade software versions, other Windows versions and other control panels are untested.

## Confirmed working on that cabinet

- Library scan (about 61,000 files across 54 systems), duplicate hiding, launching, the pause menu
- Menu navigation from the control panel
- Save and load slots
- Menu tones, the screensaver starting when idle, Steam library detection
- Systems sorting
- The self-update, end to end (Dec 23, 2026): 2.2.0 found 2.3.0 from Check for Updates, downloaded and checked it, moved the running exe to `backup\versions`, started 2.3.0 and closed, all within about five seconds. The What's New screen came up after the restart
- From the same run's log: Polycade's game list was read (1,700 entries), and the small tile pictures were made in the background (11,164 of them, checked in about 30 seconds)

## Built and tested only against simulations

These pass automated tests or a headless browser run, and have **not** been confirmed on real hardware:

- The Polycade screensaver gallery download (tested against a stand-in server with the same response shape)
- **2.6.1** (the SteamGridDB Key screen). Run in a headless browser against a stand-in SteamGridDB: typing, a paste, a refused key, an accepted one. Not run on a cabinet. Two things only a cabinet shows: that Ctrl+V reaches the screen in WebView2 (the test hands the page a paste event, it does not press the keys), and that the real SteamGridDB answers the check the way the stand-in does (the check is a search for "pac-man" with the key: refused means HTTP 401 or 403, accepted means a 200 with `"success": true`). A key is saved only after that check, so a cabinet that is offline cannot save one from the screen; the hand-made file still works there
- **2.6.0** (pull request #35, Find Missing Art). Its author ran the first version of it on a Polycade against the real SteamGridDB: 27 games looked up in about 20 seconds, 11 marquees and 3 tile pictures found, each one opened and checked to be the right game. The changes made after that have only met a stand-in SteamGridDB in the tests: the author's own second commit (failed downloads are retried, not marked missing), and what was added when it was merged (Stop, the time estimate, the quicker count for Settings, misses kept in their own folder, the size limit on pictures, marquees resized by the tile pictures' resizer). No marquee made by the merged code has been looked at on a marquee display. A library of tens of thousands has not been looked up for real: at the author's rate 60,000 games is about twelve hours, and whether SteamGridDB allows one key that many requests in a day is not known (a refusal is tried once more, then counted as a failed lookup, and five failures with nothing found ends the run). Matching is by exact name, so ROM sets named differently from SteamGridDB find nothing. The key is kept in plain text in `steamgriddb-key.txt`. The Settings > Games status was timed on a made-up library of 60,000 games on a two-core Linux machine, not on Windows
- **2.5.5** (speed work for large libraries). Run on a Polycade with about 61,000 games on Dec 24, 2026, after it updated itself from 2.5.3. Timed against the running app: the All Games list (42,925 games) in 25 ms, every version (61,419) in 33 ms, a search in about 5 ms, the search box's count in about 5 ms, a tile picture in 2 ms (9 ms at worst over 60 pictures). The count matched the list on every search tried, and all 61,419 rows of the hand-written list were well formed. On the second start the scan took 1.0 s (9 to 12 s before), the library file was left unwritten, and the start-up check of the small pictures took 1.6 s (7 to 27 s before). The gallery previews in Settings opened as they scrolled into view in WebView2. A console game and an arcade game started, paused, returned and exited, and four pause requests at once opened one menu. The pause menu was opened through Jollycade's own pause command, not the Exit button. Still not shown on a cabinet: the Steam fix (a missing wait in `reclaimFromSteam`, which only runs from a press of the Exit button with Steam in front), Windows allowing the unpacked RetroArch folder to be renamed into place (that cabinet already had the configured RetroArch, so nothing was installed; it copies as before when refused), and the first start after a restart of the cabinet. The times in `README.txt` and in the commit are from a made-up library of 60,000 games on a two-core Linux machine (`go test -bench .`)
- **2.5.4** (pull request #34, bringing a game to the front when it opens behind Jollycade). Its author ran it on a Polycade (RetroArch 1.8.5, MAME 0.275) by pushing Jollycade's window in front as a game started: a console game and an arcade game came to the front and ran, five normal starts were left alone, and the pause menu and another program put in front during a start stayed there. Not tried, by the author's own notes: the cabinet's physical buttons during these starts, and a start that was slow by itself rather than pushed behind. Here it was checked by its test (which fails without the change), the full suite and a Windows compile. The test runs the decisions against a pretend screen. That Windows lets the game take the front is shown only on a cabinet
- **2.5.3.** The safer exe swap and the limit on stalled downloads are covered by automated tests that fail without the changes, the full suite and a Windows compile. A real power cut during an update was not tried on a cabinet. The tests stop the swap at each step, which shows what is on disk at that moment; that Windows has flushed the new exe to the disk by then rests on the file being synced before it is renamed. One moment is still open: between moving the running exe aside and renaming the new one into place (two renames, a fraction of a millisecond) there is no `Jollycade.exe`. Both versions are whole on disk if the power goes just then: the old one in `backup\versions`, the new one as `Jollycade.exe.new` beside where the exe belongs. Renaming that file to `Jollycade.exe` finishes the update by hand
- **2.5.2** (pull request #33, Polycade art the game list does not name). Its author ran it on a Polycade with 375 ROMs and gives before and after counts in the pull request. Here it was checked by its test (which fails without the change), the full suite and a Windows compile, then installed on a second Polycade with a 1,700-entry game list
- **2.5.1.** Removing older exes from `backup\versions` after an update is covered by an automated test for which files go and which stay. Deleting them on a real Windows install was first run on a cabinet with the 2.5.0 to 2.5.1 update
- **2.5.0** (pull request #32, the Art Folder). Its author runs this branch on a Polycade with 479 games and 761 art files. Here it was checked by automated tests, the menu tests and a Windows compile
- **2.4.1.** 2.4.0 went out with first-run setup broken on a new install. Nothing tested a fresh install. From 2.4.1 the menu itself is run in a browser by the tests, fresh install included; see `docs/REGRESSIONS.md`. That covers the page and its data, not Windows behaviour
- **2.4.0** (pull requests #20 to #30). The pause menu and Now playing changes (#28, #29, #30) were run together on a Polycade by their author. The rest was checked by automated tests and a Windows compile: reusing unchanged folders between scans, the new box art source, artwork matched by folder, safe save slots, the reconnecting screen, download fallbacks, config locking, and the artwork path check. The scan reuse trusts file names, sizes and times: a gamelist.xml replaced with one of the same size and time is not noticed until something else in its folder changes
- **2.3.1** (pull requests #11 to #19). Only the Steam Exit-button fix was run on a Polycade, by its author. The rest was checked by automated tests and a Windows compile: safe saving of settings, log rotation, the new save slot names, the one-update-at-a-time rule, the Copying status on first start, the fixed-disk search for Xbox games, and the remembered failure of Polycade's server
- **The self-update's failure paths.** A wrong checksum, a bad zip, no network and the lock were only exercised in automated tests and a headless browser, not on the cabinet. The SHA-256 guards against a damaged or swapped download; it comes from the same GitHub repository as the zip, so it is not a signature, and the exe is still unsigned
- **2.1.0 is the first release put together from outside pull requests.** Each change was run on its author's own Polycade in some form, but the combined build was only checked by the automated tests and a Windows compile, never on a cabinet. By their authors' own notes, the exact code for the RetroArch override fix and for bezels was not run on Windows, and the firewall prompt is recognised by its English title only
- **2.0.0 features that need real hardware and have had none:** trackball navigation (Windows-only code, never run), the CRT look (the shader is handed to RetroArch with `--set-shader`; whether it loads depends on the video driver and the shader pack on the machine), RetroAchievements (Jollycade only switches it on in RetroArch's config), play time counting, and the Controls and Manual entries on the pause menu over a running game
- The controls card is built from a table of each core's default layout plus the RetroArch remap file in use. The table covers ten system families and was written from the cores' documented defaults, not checked game by game. If a core's defaults differ, the card is wrong for that core
- The lock is a convenience, not security. The code is stored in plain text in `data\state.json`
- Attract mode (1.7.0). Run only in a headless browser against a 13-game test library, never on a cabinet or against a large real library
- **The marquee display. This is the least tested part of the whole program.** The window that goes on the second screen is Windows-only code that has never been run, on any machine. Only the page it shows was tested, in a browser standing in for the second screen. It picks the first non-primary display, so a second monitor that is not a marquee gets it too. If it misbehaves, set `"noMarqueeDisplay": true` in `config.json`
- The 1.6.0 Settings sections: control tester, Windows shortcuts, RetroArch menu launch, restart and shut down, all four resets
- Launching a Steam game from Jollycade. Xbox app and GOG support has only seen fake fixtures
- Box art download (requests were made, a successful download was never observed)
- OpenBOR

## Things that depend on Polycade

- **Screensaver gallery.** Jollycade asks `api.polycade.com/api/v2/playlist?format=Standard` for the list and downloads the one you choose. That endpoint answered without a login in December 2026. Polycade can change, restrict or remove it whenever it likes, and the artwork belongs to Polycade and its artists. Nothing from it is in this repository or in the exe. If it goes away, the gallery is empty and the other screensaver choices still work.
- **First-run download.** On its first run Jollycade pulls every screensaver and marquee set from that server without asking, so the machine needs internet once and the files take disk space (how much depends on what Polycade is serving; not measured). Tested against a stand-in server only.
- **Marquee decal sets.** Same arrangement as the screensaver gallery, from `playlist?format=Marquee` on the same server, which also answered without a login. Whether Polycade attaches terms to that artwork beyond "for Polycade cabinets" is not something this project has checked. Downloaded per cabinet on request, never bundled. The download and playback were tested against a stand-in server only.
- **Menu tune, platform logos, current screensaver.** Read from Polycade's own folders on the cabinet at run time, in place. Not copied, not in this repository. On a PC without Polycade installed, Jollycade uses its own tones and plain line drawings.
- **First-run emulators.** Copied from Polycade's install if present. Otherwise downloaded from the libretro buildbot and the MAME and OpenBOR projects.

Jollycade never writes to Polycade's folders. The one thing it changes about Polycade is optional: with Start With Windows on, Polycade's startup shortcut is moved to `backup\polycade-startup` and moved back when you turn it off or uninstall.

## Not included

- Games, BIOS files, emulators
- Console or brand logos
- Bezels of its own (arcade games use the ones Polycade put on the cabinet) and MAME high score tables
- Polycade player accounts, the game store, commercial (coin) options, show/hide for single games

## Known rough edges

- The exe is unsigned, so SmartScreen warns on first run.
- Windows Defender Firewall asks about each new copy of RetroArch (a new folder counts), because RetroArch listens for Jollycade's commands. Jollycade brings the prompt to the front, taking RetroArch out of full screen until it is answered; either answer works, since the commands stay on this PC. The prompt is recognised by its English title only.
- Bluetooth, Wi-Fi and the other Windows pages open on top of Jollycade and need a mouse or keyboard.
- Not every system has been play-tested. When a game will not start, `data\last-run.log` has the emulator's own output.
- MAME games support resume only, not save slots.
- Reset Controller Maps also removes custom remaps (they are moved to the backup folder, not deleted).
- Updating MAME is deliberately left alone: MAME ROM sets are tied to a MAME version.
- `Jollycade.exe` cannot be replaced while it is running. Exit to Windows first.
- Some libretro cores are licensed for non-commercial use only.

## Legal

You are responsible for owning the games and BIOS files you use. This project is not affiliated with Polycade, the emulator projects, or any console maker. Names are used only to describe compatibility.
