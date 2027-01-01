# Regressions

Every bug fixed so far, and what stops it coming back. Before a release, `JOLLYCADE_REQUIRE_BROWSER=1 go test -race .` must pass: that runs everything in the first table. The second table is what only Windows or a real cabinet can show, and is checked by hand.

When a bug is fixed, add a row. The test must fail without the fix. If it cannot be tested off a cabinet, put it in the second table and say what to do and what to look for.

## Guarded by a test

| Bug | Fixed in | Test |
|---|---|---|
| A ZIP could exceed the extraction budget or include symbolic links | 3.5.1 | `TestZIPBudgetAndLinks`, `TestCoreZIP` |
| A GET could change settings or start an update, and the local server accepted unrelated hosts | 3.5.1 | `TestAPIMethods`, `TestLocalUI`, `TestUIUpdateNotice` |
| Turning a guidebook's page showed the cover, zoomed out, before the right page (each turn reloaded the browser's PDF viewer in a frame) | 2.9.1 | `TestUIGuidebook` (watches every frame of a turn: never an empty reader, a frame, or the cover) |
| Scrolling a game list with the mouse wheel pulled the list back to the row it had left (a free scroll, then a settle on the nearest row) | 2.9.1 | `TestUIWheelScroll` |
| First-run setup: Choose Folder closed the dialog and setup stopped (`romRoots` went to the page as `null`) | 2.4.1, #31 | `TestUIFirstRunSetup`, `TestRomRootsEmptyIsAList`, `TestAnswersHoldNoUnexpectedNulls` |
| Polycade art saved into a game's asset folder but not named in Polycade's game list did not show (marquees, tile pictures, logos, MAME bezels) | 2.5.2, #33 | `TestPolycadeLooseArt` |
| With no games yet, the Systems view and Settings > Emulators threw (`health.systems` was `null`) | 2.4.1 | `TestUIEmptyLibrary`, `TestAnswersHoldNoUnexpectedNulls` |
| Any list the page reads arriving as `null` | 2.4.1 | `TestAnswersHoldNoUnexpectedNulls` (fresh install and with a library) |
| Any screen of the menu throwing when opened | 2.4.1 | `TestUILibraryAndSettings`, `TestUIEmptyLibrary` |
| Console games not starting with CRT Look on (`--set-shader=PATH`) | 2.1.0, #4 | `TestLaunchArguments` |
| Pause menu dead on RetroArch games with an override file | 2.1.0, #9 | `TestLaunchArguments`, `TestFullConfigForCoreOverride` |
| Arcade games without Polycade's bezels | 2.1.0, #10 | `TestLaunchArguments`, `TestMameBezelDir` |
| Data race on the running session; a game's end signalled before its session was cleared | 2.1.0, #7 | `TestPCSession` under `-race` |
| Blank tiles and set names on a Polycade (its game list unused) | 2.1.0, #1 | `TestPolycadeGameList`, `TestPolycadeGameListYieldsToGamelist`, `TestPolycadeGameListOff` |
| Tile Pictures setting lost or not reported | 2.1.0, #2 | `TestTileFillPref`, `TestUILibraryAndSettings` |
| Every game marquee drawn with a black border, even one made to the size of the display | 3.1.0, #38 | `TestUIMarqueeFill`, `TestMarqueeFillPref` |
| A search started inside a collection looked only in that collection, while its count was for the whole library | 3.4.0, #43 | `TestUISearchLeavesCollection` |
| With a Polycade Yoke plugged in, its stick was the second player's in Apple II and IIGS games and a plain USB pad was left out; player 2's button unreadable in games that want the Apple's button 2 | 3.4.0, #42 | `TestComputerPadNumbers`, `TestComputerSecondPlayer` |
| Match My Controller with a Yoke and a joystick panel both plugged in listed only the yoke games; a joystick panel alone changed nothing | 3.5.0, #44 | `TestAttachedControllers`, `TestControllersLists`, `TestUIControllers` |
| Moving tiles playing when switched off, under another screen, or for more than the highlighted game's preview clip | 3.2.0, #40 | `TestTileMotion`, `TestUIMovingTiles` |
| A PC without Polycade asking Polycade's server for anything, showing its gallery or keyboard shortcuts, or naming Polycade in Settings; a cabinet's setup changing after it was decided | 3.3.0 | `TestCabinetKind`, `TestPCScreensavers`, `TestUIPCCabinet` |
| A pad read outside XInput ignored after four had come and gone | 3.3.1 | `TestPadSlotsAreReused` |
| The last emulator installed downloaded again by every Update Emulators (its release was set after the config was saved) | 3.3.1 | `TestEmulatorTagIsSaved` |
| Two writers of one file sharing a `.part` file, and no flush before the rename | 3.3.1 | `TestWriteFileAtomicTogether` |
| Exit Game racing the pause menu's opening, leaving a closing emulator frozen | 3.3.1 | `TestPauseStateTogether` (needs `-race`) |
| A release file named with a folder in it; a bezel layout with a script in UTF-16; a stray address in `instance.txt` being called | 3.3.1 | `TestDownloadNames`, `TestLayoutScript`, `TestInstanceURL` |
| Stutter from full-size artwork in tiles | 2.1.0, #3 | `TestThumbs` |
| A marquee clip taken for a game's preview video; stale marquee from the browser cache | 2.1.0, #8 | `TestMarqueeMotion`, `TestMarqueeVideoIsNoPreview` |
| The self-update installing a download that is not the published one, or under a running game | 2.2.0 | `TestUpdateCheck`, `TestUpdateInstall`, `TestUpdateRoutes` |
| The update notice nagging, or shown over a game | 2.2.0 | `TestUIUpdateNotice` |
| What's New empty for a release | 2.3.0 | `TestWhatsNew` |
| Settings lost when the cabinet is switched off at the wall; two saves at once mixing; endless log | 2.3.1, #13 | `TestWriteFileSyncReplacesAtomically`, `TestStateFileIsKeptWhenUnreadable`, `TestConfigFileIsKeptWhenUnreadable`, `TestLogRotatesWhileRunning` |
| Two ROMs with the same file name sharing save slots | 2.3.1, #14 | `TestSlotNamesDoNotCollide` |
| Two emulator updates at once; a finished update blocking the next | 2.3.1, #15 | `TestStartExclusiveRunsOneAtATime` |
| Systems shown as broken while Polycade's emulators are still being copied | 2.3.1, #16 | `TestCopyingIsNotBroken` |
| Screens hanging while Polycade's server is down | 2.3.1, #19 | `TestCatalogFailureIsRemembered` |
| Tests failing on a PC with Polycade installed | 2.3.1, #11 | `TestScreensaverGallery` |
| A failed save destroying the save already in the slot | 2.4.0, #20 | `TestReplaceFileKeepsOldOnFailure` |
| gamelist.xml or a slot name pointing at files outside their folders | 2.4.0, #21 | `TestContainedPath`, `TestGamelistMediaStayInSystemFolder`, `TestValidSlot`, `TestStatePictureSlotChecked` |
| Crash when settings change during a scan or a launch | 2.4.0, #22 | `TestConfigSetWhileRead` under `-race` |
| One failed MAME or OpenBOR download ending the install | 2.4.0, #23 | `release_asset_test.go` |
| Box art never arriving; an error page saved as a cover | 2.4.0, #24 | `boxart_test.go` |
| Every regional copy of a game getting the same picture | 2.4.0, #25 | `TestMediaPrefersFolderBesideROM` |
| A reused scan differing from a full scan | 2.4.0, #26 | `scan_cache_test.go` |
| The screen left stale after missed events | 2.4.0, #27 | `TestEmitClosesSlowListener`, `TestEventsStreamEndsWhenDropped` |
| Escape (sent by the Exit button on some cabinets) quitting the game or closing the pause menu | 2.4.0, #28 | `TestUIGameSession`, `TestLaunchArguments` |
| The screen behind a running game: wrong buttons, or acting on Escape | 2.4.0, #29 | `TestUIGameSession` |
| A power cut during the self-update leaving no working exe (the new one was copied into place after the old one was moved away) | 2.5.3 | `TestUpdateSurvivesPowerCut`, `TestUpdatePutsOldExeBack` |
| A download that stops arriving holding the update, or an emulator install, for ever | 2.5.3 | `TestDownloadGivesUpWhenNothingArrives` |
| A game that opens slowly left behind Jollycade, or raised over the pause menu or another program | 2.5.4, #34 | `TestStartWatch` |
| The pause menu's open flag written by the controller watcher and the page and read by every request about the session, with no lock (a data race; two Exit presses at once could open the menu twice) | 2.5.5 | `TestPauseMenuFlagIsSafeToShare` under `-race` |
| Settings > marquee switch reading which game the marquee shows without its lock | 2.5.5 | `TestMarqueePrefIsSafeToShare` under `-race` |
| Re-reading the stores re-marked the best version of every game on the games the menu was showing | 2.5.5 | `TestStoreRefreshLeavesShownGamesAlone` under `-race` |
| Box art still fetched for tiles that had scrolled away, each one holding a connection the menu needed | 2.5.5 | `TestArtFetchStopsWhenNotWanted` |
| A screensaver or marquee download that stops arriving holding every other one for up to half an hour | 2.5.5 | `TestGalleryDownloadGivesUpWhenNothingArrives` |
| The search box loading the whole game list for every pause in typing (4 MB with 60,000 games) | 2.5.5 | `TestGamesCount`, `TestUILibraryAndSettings` |
| The library cache written out and flushed at every start though nothing had changed | 2.5.5 | `TestCacheIsLeftAloneWhenNothingChanged` |
| An older save of state.json landing over a newer one (possible once saves are written outside the state lock, as they are from 2.5.5) | 2.5.5 | `TestStateSavesLandInOrder` |
| The 2.5.5 speed work giving a different answer from the code it replaced: the picture resizer, the hand-written game list, the kept media listings, pictures noted as needing no small copy, moving an unpacked emulator into place | 2.5.5 | `TestShrinkMatchesReference`, `TestGamesListIsValidJSON`, `TestMediaListFollowsTheFolder`, `TestThumbRemembersOriginals`, `TestMoveTree`, `TestMaxPlayers` |
| Find Missing Art asking the disk about every game, two to four times each, whenever Settings > Games opened (#35 as sent: about 360 ms and 1.5 million pieces of memory for 60,000 games on Linux, more on Windows) | 2.6.0 | `TestArtWantsMatchesTheDisk`, `BenchmarkFindArtStatus60k` |
| Find Missing Art sending the page an event for every game, fast enough to get the page's event stream closed | 2.6.0 | `TestFindMissingArtRunsQuietly` |
| Find Missing Art counting, and walking through again, games SteamGridDB had just had nothing for | 2.6.0 | `TestFindMissingArtRunsQuietly` |
| A lookup that takes hours with no way to stop it | 2.6.0 | `TestFindMissingArtStops`, `TestUIFindMissingArt` |
| A miss noted in a folder the scan reads, so the next start scanned that whole system again | 2.6.0 | `TestFindArtMissLeavesScanAlone` |
| A downloaded picture claiming an enormous size opened anyway (four bytes of memory a pixel) | 2.6.0 | `TestFindArtRefusesHugePictures` |
| A marquee built one pixel at a time through the picture's interface: nine million pieces of memory and a quarter of a second each | 2.6.0 | `TestBuildMarqueeBlendsLogoOverHero`, `TestFindArtFor`, `BenchmarkBuildMarquee` |
| A listed picture that failed to download marked as missing for 30 days, or leaving a logo-only marquee (#35 review) | 2.6.0, #35 | `TestFindArtForDownloadFailures` |
| Find Missing Art and Download Box Art fetching a picture for the same game (#35 review) | 2.6.0, #35 | `TestNeedsPictureLeavesCoversToBoxArt` |
| Found art replacing art the owner already had, or a stand-in logo beating a found marquee | 2.6.0, #35 | `TestScanUsesFoundArtInGaps` |
| The wrong game's art taken from SteamGridDB's loose search | 2.6.0, #35 | `TestSGDBFindGame` |
| The SteamGridDB key file's name shown in a sentence that wrapped at its hyphen, so the file got named without it and Find Missing Art did nothing | 2.6.1 | `TestSGDBKeyFileNames`, `TestUIFindMissingArt` |
| A wrong SteamGridDB key found out only when a lookup started | 2.6.1 | `TestFindArtKeySave`, `TestUIFindMissingArt` |
| A bezel from Artcade handed to MAME without a look inside it (#36 as sent: any valid zip was kept) | 2.7.0 | `TestCheckBezelZip` |
| Stop not working while the Artcade list was being read (#36 as sent) | 2.7.0 | `TestFindMissingArtStopsWhileReadingArtcade` |
| Artcade taking a similarly named set's art, or asking again about a game it had just answered for | 2.7.0, #36 | `TestArtcadeFillsGaps`, `TestArtcadeNotesWhatItAsked` |
| A chosen picture not winning over the Art Folder, changing a file outside `data\art\chosen`, or staying after Automatic | 2.7.0 | `TestChooseArt` |
| A game's page still showing the old picture after one was chosen (the browser keeps pictures for a day) | 2.7.0 | `TestChooseArt`, `TestUIChooseArt` |
| Choose Art's list going stale after a choice, so the choice did not show as chosen | 2.7.0 | `TestUIChooseArt` |
| A chosen bezel losing to another bezel | 2.7.0 | `TestChosenBezelComesFirst` |
| A SteamGridDB picture over 8 MB cut off at the limit without a word, then failing to open on every run (21 games in the first 40 minutes of a real run) | 2.7.1 | `TestGetArtRefusesNotTruncates`, `TestSGDBPassesOverDamagedPictures` |
| Every version of a game asking SteamGridDB the same questions and building the same marquee (970 marquees for 448 titles on a real run) | 2.7.1 | `TestFindMissingArtAsksOncePerTitle` |
| A lookup lost when Jollycade closed, updated or lost power | 2.7.1 | `TestFindMissingArtCarriesOn` |
| Choose Art told "no game by this exact name" for a port released years after the game of that name (Galaga for the Atari 7800, on a cabinet) | 2.7.2 | `TestChooseArtShowsEverySameNamedGame` |
| A choice in Choose Art waiting on a scan of the whole library (4 to 6 seconds on a cabinet with 61,417 files while Find Missing Art ran) | 2.7.2 | `TestChooseArt` |
| Two pages on two games putting each other's Choose Art lists out of date | 2.7.2 | `TestChooseArt` |
| A game filed with its words in another order finding no art ("007 - GoldenEye" for "GoldenEye 007", on a cabinet), and Choose Art offering nothing when the name is only near | 2.7.2 | `TestOddlyNamedGamesFindArt` |
| A light command with a wrong byte, a hello sent twice or not at all, a failed command remembered as sent, or a controller matched to the wrong row of the table | 2.8.0 | `TestLightTable`, `TestCabinetLights` |
| Cabinet Lights offering a device that is not a light controller, or showing a color or effect that was not sent | 2.8.0 | `TestUICabinetLights` |
| The hardware page writing to a device other than the Polycade keyboard, or answering while locked | 2.8.1 | `TestHardwareSendsOnlyToTheKeyboard` |

## Only a cabinet can show

Windows-only code: window focus, real emulators, real Steam. Check these on a cabinet after any change to `platform_windows.go`, to `openMenu`, `closeMenu`, `onPad`, `bringGameToFront`, `watchFirewall`, `reclaimFromSteam` or `keepMenuInFront` in `emu.go`, or to the swap in `selfupdate.go`.

| Bug | Fixed in | How to check |
|---|---|---|
| A PS3 game in exclusive full screen held the screen: the Windows key and Exit did nothing | 3.0.0 | `TestRPCS3Borderless` for the setting. On a cabinet: start a PS3 game, press Exit, the pause menu comes up |
| A Switch Pro Controller listed by Windows with a dead Bluetooth link: nothing in the menu or in Eden, and Eden stalling ten seconds at every start | 3.0.0 | Let the pad sleep, press a button on it: within half a minute Jollycade's menu says it has lost its link. Hold the sync button: "Switch Pro Controller connected", and `data\arcade.log` has the "pad pairing:" lines |
| Eden with no controller at all (its command-line program only knows the keyboard) | 3.0.0 | `TestEdenControls`, `TestEdenPads`, `TestSDLGUIDs`. On a cabinet: start a Switch game, `data\arcade.log` lists "eden: player N is" for each pad, and the pad steers the game |
| With Steam in front and refusing to be minimized, Jollycade ran one processor core flat out for up to four seconds after every Exit press | 2.5.5 | With Steam running and in front, press Exit: in Task Manager Jollycade stays near 0% CPU |
| A RetroArch update copied some ten thousand unpacked files one by one and left the unpacked copy behind | 2.5.5 | Settings > Emulators > update RetroArch: `emulators\retroarch-<version>` holds retroarch.exe and its folders, and `data\dl\ra-<version>` is gone or empty. `TestMoveTree` covers the move itself; Windows refusing the rename (it then copies as before) is what only a cabinet shows |
| A game that opens slowly left running behind Jollycade | 2.5.4, #34 | Restart the cabinet and start a console game first, then an arcade game: each one is in front by itself. If Jollycade had to step in, `data\arcade.log` says "opened behind Jollycade; brought to the front" |
| Exit during a MAME game froze the cabinet | 2.1.0, #5 | Start a MAME game, press Exit: the pause menu comes up in front. Return to Game and Exit Game both work |
| First RetroArch start looked frozen (Windows Firewall prompt behind the game) | 2.1.0, #6 | Start a game from a RetroArch folder Windows has not asked about: the prompt comes to the front, and the game returns full screen once it is answered |
| Steam coming up on Exit after a Steam game has run | 2.3.1, #17 | Run a Steam game, close it, start an emulated game, press Exit twice: pause menu, then back to the game. Steam never shows |
| The pause menu hidden, or dead to the controls, when another program takes the screen | 2.4.0, #30 | With Steam running, press Exit in a game: the menu is in front and the stick moves through it |
| Slow start with empty card readers or lost network drives | 2.3.1, #18 | Start with a card reader attached and no card in it: store games show without a pause of several seconds |
| The Polycade Yoke did nothing in the menus (it is a USB joystick, not an XInput controller) | 3.1.0, #37 | With a Yoke plugged in, `arcade.log` says "yoke: connected" and steering moves through the menus. Unplug it and plug it in again: it works again within a few seconds. `TestYokeActions` and `TestYokeScale` cover the mapping |
| The self-update: swapping the running exe and restarting | 2.2.0 | Settings > General > Check for Updates with a newer version published: it downloads, restarts by itself, shows What's New, and the old exe is in `backup\versions` (from 2.5.1, only that one: `TestPruneOldExes` covers which files are removed). Confirmed on a cabinet for 2.2.0 to 2.3.0 |
