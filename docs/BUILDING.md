# Building

## Requirements

- Go 1.24 or newer. No C compiler (CGO is off). Cross-compiles from Linux or macOS.
- To run it: Windows 10 or 11 with the WebView2 runtime (part of Windows 11, and of any PC with Edge).

## Build the exe

```
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-H windowsgui -s -w" -o Jollycade.exe .
```

- `-H windowsgui` stops a console window opening.
- The icon comes from `rsrc_windows_amd64.syso`, generated from `icon.ico` with `github.com/akavel/rsrc` (`rsrc -ico icon.ico -arch amd64`). Regenerate it only if you change the icon.
- `go.mod` replaces `golang.org/x/sys` with its GitHub mirror at v0.28.0. That was for a build machine that could only reach GitHub. Remove the `replace` line if you prefer the normal module path.
- The UI in `ui/` is embedded with `go:embed`. There is no JavaScript build step and no npm.
- `ui/pdfjs/` holds Mozilla's pdf.js 3.11.174 as published on npm (`pdfjs-dist`, the two files `build/pdf.min.js` and `build/pdf.worker.min.js`, unchanged, with its Apache 2.0 licence). It draws guidebook pages and is loaded the first time a guidebook is opened. 3.11 is the last line that decodes JPEG 2000 scans, which the Internet Archive's PDFs use, without a separate WebAssembly file.

## Run without Windows (development)

```
go run . --dev --dir ./devdata
```

Serves the UI at `http://127.0.0.1:8777/dev/` for any browser. On non-Windows builds the window, controller, registry and process code are stubs (`platform_other.go`). Test hooks:

- `JOLLYCADE_FAKE_STEAM=<dir>` pretends Steam is installed there
- `JOLLYCADE_FAKE_RUNNING=<file>` pretends a store game is running while the file exists
- `JOLLYCADE_FAKE_PAD=1` pretends one controller is connected
- `JOLLYCADE_FAKE_HID=<file>` names a file of USB ids, one a line, that stand for what is plugged in (`vid_32be&pid_2051` is the Yoke)
- `JOLLYCADE_FAKE_MARQUEE=1` pretends a marquee display is attached. Open `/dev/marquee.html` in a second browser window to stand in for it
- `"polycadeApi"` in `config.json` points the screensaver gallery at another server

## Tests

```
go test .
JOLLYCADE_REQUIRE_BROWSER=1 go test -race .
```

About 40 seconds. They use a fake RetroArch (a UDP listener that answers network commands), stand-in emulators, fake Steam/Xbox/GOG folders, a fake Polycade playlist server, a fake release server and a fake Internet Archive. No real emulator is ever started by the tests.

The menu itself is tested too: `ui_test.go` runs `ui/app.js` in headless Chrome against a real `App` and clicks through first-run setup, the library, every Settings section, the update notice and a game session. Any JavaScript error the page throws fails the test. `browser_test.go` is the small driver for that (the DevTools protocol by hand, no dependency). Chrome or Chromium is found on the PATH or through `JOLLYCADE_CHROME`. Without one those tests are skipped, unless `JOLLYCADE_REQUIRE_BROWSER=1`, which CI and every release use. They do not run on Windows.

`perf_test.go` holds the speed work of 2.5.5 and its measurements, on a made-up library of 60,000 games:

```
go test -run xxx -bench . -benchmem
```

`BenchmarkGamesList60k`, `BenchmarkGamesSearch60k` and `BenchmarkSearchCount60k` time the game list, a search and the search box's count. `BenchmarkFindArtStatus60k` times what Settings > Games asks about missing art each time it opens, and `BenchmarkBuildMarquee` the making of one marquee (both in `findart_test.go`). `BenchmarkGuideMatch` (in `guides_test.go`) times one game looked for in a manual pack of 3,000, by name and by words. `BenchmarkShrink` times the picture resizer next to `BenchmarkShrinkReference`, the one it replaced, which is kept in the tests so the new one can be held to the same pixels. Measure before and after any change to those paths.

`docs/REGRESSIONS.md` lists every bug fixed so far and the test that guards it. A bug fix is not done until a test fails without it, or it is on that file's list of things only a cabinet can show.

## Layout

| File | What is in it |
|---|---|
| `main.go` | startup, config, saved state, HTTP routes, events |
| `systems.go` | the table of systems, cores and file types |
| `scan.go` | ROM scan, gamelist.xml, duplicate grouping |
| `artfolder.go` | the owner's own artwork folder |
| `findart.go` | Find Missing Art: marquees and tile pictures looked up on SteamGridDB |
| `artcade.go` | Artcade, the second source for Find Missing Art, and bezels |
| `artpick.go` | Choose Art: one game's art, listed from every source and chosen by the owner |
| `guides.go` | Guidebooks: a game's manual looked up on the Internet Archive, read, and saved |
| `emu.go` | launching, the pause menu, save slots |
| `mamecomp.go` | computers MAME runs (Apple II, IIGS): one machine for every disk, its controls, start keys and resume points |
| `standalone.go` | PCSX2, RPCS3 and Eden: emulators that run as their own programs, how each is downloaded, started and what it needs from the owner |
| `eden.go` | Eden's controllers: the SDL GUID of each connected pad, made as SDL makes it, and the bindings written into Eden's settings before a game |
| `kind.go` | Which setup this is, a Polycade or any other PC: decided once at first start, kept in state.json, overridden by `"cabinet"` in config.json. Also the list of Jollycade's own screensavers (drawn in `ui/app.js`, `SCENES`) |
| `perf.go`, `perf_windows.go` | Game Detail: the PC's processor and graphics read from the registry, the level auto picks from them, the owner's own choice |
| `switchpad.go`, `hidpad_windows.go` | a Switch Pro Controller read by Jollycade itself (it is not an XInput pad), for the menus and the Home button; what XInput says about its own pads |
| `pc.go` | Steam, Xbox app and GOG libraries |
| `v2.go` | hiding, the lock, collections, play time, CRT look, controls card, manuals |
| `cabinet.go` | screensaver gallery, marquee display state, control test, resets, Windows shortcuts |
| `extras.go` | menu tones and screensaver sources |
| `sysart.go` | system pictures |
| `setup.go` | first-run setup, folder picker, box art |
| `update.go` | emulator and core downloads |
| `selfupdate.go` | Jollycade updating itself from `release/latest.json` |
| `whatsnew.go` | the What's New screen, read from the `NEW IN` section of `README.txt` built into the exe |
| `platform_windows.go` | window, XInput, registry, processes |
| `controllers.go`, `controls.txt`, `controls_gen.go` | the Controllers view and Match My Controller: which controllers each arcade game suits, looked up in `controls.txt`. That list is made from MAME's `-listxml` by `go run controls_gen.go mame0275.xml > controls.txt`; corrections go in the lists in `controls_gen.go` |
| `yoke.go`, `yoke_windows.go` | the Polycade Yoke: a USB joystick turned into the menu actions a controller gives |
| `ui/` | the whole interface: one HTML, one CSS, one JS file |

## How it works

One Go process runs a web server on `127.0.0.1` at a random port behind a random path token and shows it in a WebView2 window. The control panel is read with XInput in Go and sent to the page as events. Games run as separate processes. RetroArch is controlled over its UDP network command port (55355).

Save slots: RetroArch 1.22.2 ignored `state_slot` from an appended config, so Jollycade owns the slot files itself (`<game>.<pathhash>.slotN.state`, where the path hash keeps two ROMs with the same file name apart). A save tells RetroArch to save, finds the file that changed, and copies it to the slot. A load copies the slot back and tells RetroArch to load. Slots from older versions (`<game>.slotN.state`, and `<game>.stateN` from 1.3.0) are still read until the game saves over them.

## Releasing

Installed copies (2.2.0 and later) find new versions by reading `release/latest.json` from the `main` branch, about once a week. A release is one commit on `main` that:

1. sets `const version` in `main.go`, and updates `README.txt` (first line and a `NEW IN <version>` section). That section is what the What's New screen shows after an update, so keep its layout: an optional opening line at the left edge, then rows with a label of at most 14 characters starting in column 3 and the text starting in column 17, continued on lines indented 16 spaces, and a blank line at the end. `TestWhatsNew` fails when the running version has no such section
2. adds `release/Jollycade-<version>.zip`, holding `Jollycade/Jollycade.exe`, `Jollycade/README.txt` and `Jollycade/LICENSE.txt`
3. removes every zip from `release/` except the new one and the one before it. The one before stays because GitHub's file servers hand out the old `latest.json` for a few minutes after a push, and a cabinet updating in that window still asks for the old zip. Older versions are in the git history if one is ever needed
4. rewrites `release/latest.json` to name that zip:

```
{"version": "2.2.0", "zip": "Jollycade-2.2.0.zip", "sha256": "<sha256 of the zip, hex>", "size": <zip size in bytes>, "notes": ["up to 8 short lines", "shown in the update notice"]}
```

Jollycade refuses the file unless `version` is plain dotted numbers, `zip` is a bare `Jollycade-<numbers>.zip` name, `sha256` is 64 hex digits and `size` matches the download. Change `latest.json` last and only in the same commit as the zip it names: the moment it is on `main`, cabinets start offering that version. `"updateUrl"` in `config.json` points a copy at another folder of the same shape, for testing.
