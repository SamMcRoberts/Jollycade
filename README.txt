JOLLYCADE 3.5.1
===============
A fast, free game menu for arcade cabinets running Windows. Built on a Polycade, and
made to run on any PC cabinet: it downloads its own emulators and needs nothing of Polycade's.
It starts in seconds, saves your place in every game, hides duplicate ROMs, and is driven
entirely by the control panel. Not affiliated with or endorsed by Polycade.

NEW IN 3.5.1
------------
  Downloads     Jollycade checks how much space a ZIP needs before
                unpacking it and skips symbolic links.
  Menu          Only requests addressed to this copy of Jollycade
                reach the menu. Opening a link can no longer change
                settings, start an update or shut down the cabinet.

NEW IN 3.5.0
------------
Sent in by superpea.
  Joystick      Match My Controller now counts a joystick panel as a
                controller. With one plugged in beside a Yoke, TeeOff
                or SpinFlight, Games lists the games that suit
                either, for example "Yoke and Joystick Games".
  On its own    With only a joystick panel plugged in, the setting
                leaves out the trackball, spinner, flight stick, dual
                joystick and yoke games. Before, it changed nothing.
  Good to know  An Xbox 360 pad looks the same to Windows as a
                joystick panel, so it counts as one. 4-way and 8-way
                panels cannot be told apart. The setting is still off
                unless you turn it on.

NEW IN 3.4.0
------------
Two changes sent in by superpea.
  Controllers   A new entry in the side bar, after Systems. It lists
                arcade games by the controller they suit: 4-way,
                8-way and dual joysticks, flight stick, spinner,
                trackball, yoke, buttons only. A game's page names
                its controllers too.
  Match mine    Settings > Controller > Match My Controller. With it
                on, plugging in a Yoke, TeeOff or SpinFlight leaves
                only the games for it in Games. A button above the
                list brings the rest back. Off unless you turn it
                on.
  Second pad    In Apple II and IIGS games any second pad is player
                2, XInput or plain USB, and the Polycade Yoke no
                longer takes its place. For games that read player
                2's button as the Apple's button 2, like One on One,
                see "pad2" under APPLE II AND IIGS below.
  Search        A search started inside a collection looks in the
                whole library, as its count always said.

NEW IN 3.3.2
------------
  Saved files   Saving a file waits a moment and tries again when
                Windows says the old one is busy, in place of giving
                up. Found by the first Windows test run of 3.3.1.

NEW IN 3.3.1
------------
Fixes from an outside review of the code. Nothing new on screen.
  Controllers   A Switch Pro Controller that had been connected or
                paired four times was not read again until Jollycade
                was restarted. Its place is now handed on.
  Emulators     Update Emulators downloaded the last emulator it had
                installed again every time. It now remembers which
                release it has.
  Pause menu    Exit Game pressed as the pause menu opened could
                leave a closing emulator frozen for a few seconds.
  Saved files   Emulator settings, the SteamGridDB key and found art
                are flushed to the disk before they replace the old
                file, so a power cut cannot leave half of one.
  Downloads     A release file is kept by its plain name only. A
                bezel from Artcade is read as MAME reads it, so a
                script cannot hide in another text encoding.
                Polycade's pictures and videos come over https only.

NEW IN 3.3.0
------------
Jollycade now sets itself up for the cabinet it is on.
  Two setups    On first start it looks for Polycade's software. A
                Polycade gets Polycade's screensaver gallery, marquee
                sets, logos, menu tune and keyboard lights, as before.
                Any other PC gets none of that, asks nothing of
                Polycade's server, and the menu names no Polycade.
  Screensavers  Five new ones drawn by Jollycade itself: Warp, Neon
                Grid, Plasma, Vectors and Bounce, or all in turn.
                Settings > Screensavers. No download, on any cabinet.
                A PC with no Polycade uses them from the start.
  System tiles  A system with no picture of its own now shows its
                drawing on a color of its own.
  Your cabinet  A cabinet already running Jollycade keeps what it
                has. See TWO SETUPS below to change it by hand.

NEW IN 3.2.0
------------
Three changes sent in by superpea.
  Apple II      Two new systems, Apple II and Apple IIGS, run by
                MAME. Disks go in ROM folders named apple2 and
                apple2gs. The stick and A and B are the Apple's
                joystick, the other buttons type the few keys games
                ask for. MAME needs the computers' own ROMs: What It
                Needs names them. See APPLE II AND IIGS below.
  Moving Tiles  Settings > Games > Moving Tiles. Game tiles can play
                moving art from your Art Folder, or a game's preview
                clip: on the tile you stop on, or on every tile on
                screen. Off unless you turn it on.
  Shift letter  On a keyboard, Shift and a letter jumps to the first
                game under that letter.
  First start   The first start after this update reads the ROM
                folders afresh, which takes a little longer once.

NEW IN 3.1.0
------------
Two changes sent in by superpea.
  Yoke          The Polycade Yoke, the flight-style one, now moves
                through the menus: steer to move, buttons 1 and 2
                select, 3 and 4 go back. Up and down are reversed,
                as on an aircraft. It does not open the pause menu.
  Game Marquees On a marquee display, a game's marquee now runs to
                the edges. Before, every one was drawn with a black
                border. Settings > Screensavers > Game Marquees
                brings the border back.

NEW IN 3.0.0
------------
PlayStation 2, PlayStation 3 and Nintendo Switch games.
  New systems   Put games in ROM folders named ps2, ps3 and switch.
                They run in PCSX2, RPCS3 and Eden. Update Emulators
                downloads each one from its own project, and only
                when you have games for it.
  What you add  Each needs something from your own console: a PS2
                BIOS, Sony's PS3 system software file, the keys from
                your Switch. A game's page names the file and the
                folder to put it in.
  Pause menu    Exit opens the pause menu in these games too. PS2
                games have Save State, Load State and Resume. PS3
                and Switch games do not: their emulators have no way
                to be told to save.
  Controllers   Xbox pads and the control panel are set up in all
                three emulators at each start. A gamepad plugged in
                is player 1 and the panel moves to player 2.
  Switch Pro    A Nintendo Switch Pro Controller on Bluetooth works
                the menus, the pause menu and Switch games. When it
                loses its link, as it does after sleeping, Jollycade
                says so: hold its sync button and it is paired again.
                Settings > Controller > Pair a Switch Pro Controller
                pairs a new one.
  Game Detail   Jollycade reads the PC's processor and graphics and
                sets Switch games to suit. Settings > Emulators >
                Switch Game Detail turns it up or down.
  Settings      Settings with more than two choices open a list that
                says what each choice does, in place of stepping
                through them one press at a time.
  What It Needs A system waiting on a BIOS, system software or keys
                is listed in Settings > Emulators under Needs a File
                From You: which file, what it is, the folder it goes
                in, and a button that opens that folder. A game that
                cannot start for want of one has What It Needs on its
                page.
  First try     Run on one cabinet, with one game for each system.
                PS3 and Switch games ask a lot of a small PC. If one
                will not start, data\last-run.log says why.

NEW IN 2.9.2
------------
Guidebooks, tidied after a second look on a cabinet.
  LB and RB     Previous Page and Next Page now show the panel button
                that does the same: LB and RB. The bumpers turn pages
                too.
  Mouse wheel   The list stopped a pixel or two short of the row it
                was gliding to. It lands on the row.

NEW IN 2.9.1
------------
Guidebooks, after their first use on a cabinet.
  Page turns    Turning a page showed the cover for a moment and then
                zoomed to the right page. Jollycade now draws the
                pages itself, each fitted to the screen, with the next
                one made ready ahead of time: a turn is one page
                swapped for another.
  Open booklet  Upright pages show two at a time, side by side, the
                way the booklet opens. The reader says which pages are
                showing and how many there are.
  Bumpers       The bumpers and shoulder buttons turn pages, as well
                as Previous Page and Next Page.
  Mouse wheel   Scrolling a game list with a mouse wheel pulled the
                list back and forth as it settled on a row. A notch
                now glides the list one whole row.

NEW IN 2.9.0
------------
Guidebooks: a game's instruction booklet, found online and kept.
  Guidebook     A new button on every ROM game's page. It looks the
                game up in the manual collections on the Internet
                Archive and lists what it finds, each under its own
                name. Choose one to read it. Save keeps it.
  Read          A game with a guidebook shows Read Guidebook on its
  Guidebook     page from then on, and Guidebook on the pause menu.
                A manual kept with the ROMs shows the same way.
  Other words   Search Other Words looks under another name, for a
                ROM filed under an odd one.
  First try     This has not met the real Internet Archive or run on
                a cabinet yet. If a search finds nothing, or a
                guidebook will not open, data\arcade.log says why.

NEW IN 2.8.1
------------
Cabinet Lights, after its first use on a cabinet.
  It works      The lights on a Polycade answered: found over
                Bluetooth as ELK-BLEDOB, and colors set from the
                menu showed on the strip.
  Under the     Tools for finding out whether the Polycade keyboard's
  hood          lights can be set from the PC. Nothing new to see in
                the menu yet.

NEW IN 2.8.0
------------
The cabinet's lights, from the menu.
  Cabinet       Settings, General, Cabinet Lights sets the LED strip
  Lights        on the back of the cabinet: on and off, color,
                brightness, moving effects and their speed. It
                reaches the strip over Bluetooth, the way the Lotus
                Lantern phone app does. Close the phone app first,
                then choose Find the Lights.
  Keyboard      Keyboard Lights lists the backlit keyboard's own
  Lights        shortcuts. The keyboard sets its lights by itself,
                with Fn held down, and no program can press Fn.
  First try     The Bluetooth side has not run on a cabinet yet. If
                the lights do not respond, try another Controller
                Type on the Cabinet Lights page.

NEW IN 2.7.2
------------
Choose Art, after its first use on a cabinet.
  More to pick  Art is shown from every SteamGridDB game of the same
                name, with its year. Before, a console version from
                years after the arcade game was told there was none.
  Odd names     A game filed under an odd name still finds art. When
                SteamGridDB has nothing by the exact name, Choose Art
                shows what its search offers, each under SteamGridDB's
                own name for you to check. "007 - GoldenEye" now finds
                "GoldenEye 007" in Find Missing Art too: the same
                words in another order count as the same game.
  Quicker       A choice shows at once. It used to wait for a scan of
                the library, about five seconds on a big one.

NEW IN 2.7.1
------------
Find Missing Art, after its first run on a very large library.
  Carries on    A lookup that is running when Jollycade is closed,
                updates or loses power starts again by itself at the
                next start, from where it had got to.
  Faster        Copies of one game (other regions and revisions) no
                longer ask SteamGridDB the same thing each. On a
                library with many versions that is about half the
                requests.
  Big pictures  Some marquees failed every time because the picture
                they are made from was cut off part way through the
                download. Fixed, and when a picture is damaged the
                next best one is used.

NEW IN 2.7.0
------------
Art you choose yourself, and a second place to find it.
  Choose Art    On every game's page. It shows all the tile pictures,
                marquees and bezels there are for that game, on the
                cabinet and online, and the one you choose becomes
                the game's art. Automatic puts it back.
  Artcade       Settings > Games > Artcade Art, off until you turn it
                on. Find Missing Art then also looks in the art
                collection Polycade owners share, which has arcade
                marquees SteamGridDB lacks. Sent in by nathanpalmer.
  Bezels        With Artcade on, Find Missing Art fetches bezels for
                arcade games that have none.
  No key needed Artcade works without a SteamGridDB key.

NEW IN 2.6.1
------------
An easier way to give Find Missing Art its SteamGridDB key.
  Key screen    Settings > Games > SteamGridDB Key. Type the key or
                paste it with Ctrl+V and choose Save. No file to make
                or name.
  Checked       Jollycade asks SteamGridDB about the key before saving
                it, so a wrong one is caught there and not at the
                start of a lookup.
  File name     A key file named steamgriddbkey.txt, without the
                hyphen, now works too. The old note showed the name
                broken across two lines right at the hyphen.

NEW IN 2.6.0
------------
Find Missing Art, sent in by nathanpalmer on GitHub.
  Missing art   Settings > Games > Find Missing Art looks up games with
                no marquee or no tile picture on SteamGridDB, a free
                community art site. It needs a free key of your own
                and does nothing until you add one. README.txt says
                how, under MISSING ART FROM STEAMGRIDDB.
  Marquees      Made from the game's widest picture there, cut to the
                marquee's shape, with the game's logo over it.
  Only gaps     What it finds never replaces art you have. Your Art
                Folder, art next to the ROMs and Polycade's own all
                come first.
  Right game    Art is taken only when SteamGridDB has the game under
                the same name, so some games get nothing rather than
                another game's art.
  Big libraries It says how long the lookup will take before it starts,
                runs in the background, and stops when you choose it
                again. What it found by then is kept.
  Settings      The art choices in Settings > Games now sit together
                under Artwork, with a note on where art comes from.

NEW IN 2.5.5
------------
Faster with a big library. Times are for a library of 60,000 games.
  Search        The count of matches under the search box no longer
                loads the whole game list after every letter. That was
                4 MB each time. It now takes a few thousandths of a
                second.
  Game lists    All Games and search results arrive three to four times
                faster.
  Tile pictures The small copies are resized about three times faster.
                Tiles on screen now come before the background run, and
                the check at every start is shorter.
  Starting      Quicker: the library file is no longer written out
                again when nothing changed, the stores are read once,
                and less of Polycade's art is looked up.
  Box art       Covers for tiles you have scrolled past are no longer
                fetched, so the menu stays quick while art downloads.
  Saving        A slow disk no longer holds the menu up while a
                favorite or a setting is saved.
  Emulators     A RetroArch update is moved into place, not copied file
                by file.
  Fixed         A screensaver or marquee download that stopped arriving
                held the others up for as long as half an hour.
  Fixed         With Steam in front after Exit, Jollycade could use a
                whole processor core for a few seconds.
  Fixed         Two presses of Exit at the same moment could open the
                pause menu twice.

NEW IN 2.5.4
------------
Sent in by superpea on GitHub.
  Slow starts   Fixed: a game that was slow to open could end up running
                behind Jollycade. The screen stayed on "Taking a while?"
                and a console game sat paused. Jollycade now brings the
                game to the front itself. The pause menu, the Windows
                Firewall prompt and any other program you have opened
                are left in front.

NEW IN 2.5.3
------------
  Updates       Safer: a power cut while Jollycade updates itself can no
                longer leave a half-written Jollycade.exe. The new
                version is written to disk in full before the old one is
                moved aside.
  Downloads     A download that stops arriving is given up after a
                minute. Before, it could wait for ever and block the
                next update until Jollycade was restarted.

NEW IN 2.5.2
------------
Sent in by nathanpalmer on GitHub.
  Polycade art  Fixed: marquees, tile pictures, logos and MAME bezels
                saved straight into a game's folder under Polycade's
                assets, without being added to Polycade's game list,
                did not show. Art tools save them that way. They show
                now. Art the game list names still comes first.

NEW IN 2.5.1
------------
  Old versions  After an update, only the version you just replaced is
                kept in backup\versions. Older copies left there by
                earlier updates are removed, so the folder stops growing.

NEW IN 2.5.0
------------
Sent in by superpea on GitHub.
  Art Folder    Settings > Games > Art Folder. A folder of your own
                artwork, kept apart from the ROMs: tile pictures,
                marquees (still or moving), preview clips and MAME
                bezels. What is in it wins over all other art. Off until
                you choose a folder. README.txt has the layout, under
                YOUR OWN ARTWORK.

NEW IN 2.4.1
------------
  First start   Fixed: on a new install of 2.4.0, setup stopped at Choose
                Folder and no games could be added. Found and fixed by
                nathanpalmer on GitHub.
  No games yet  Fixed: with an empty library, the Systems screen and
                Settings > Emulators did not open.

NEW IN 2.4.0
------------
Sent in by nathanpalmer on GitHub.
  Faster scans  System folders that have not changed since the last scan
                are not read again. Starting up and Scan for Games are
                much quicker on a big library.
  Pause menu    It stays in front and keeps working with the controls
                when another program, such as Steam, takes the screen.
                On cabinets whose Exit button also sends Escape, that no
                longer quits the game or closes the menu straight away.
  Now playing   The screen behind a running game is simpler: Show Game
                and Close Game, and the controls work on it.
  Box art       Download Box Art works again. Covers now come from
                libretro's collection on GitHub, and a cover that could
                not be fetched is tried again later.
  Artwork       With regional subfolders (USA, Europe), each game gets
                the picture from the folder beside it.
  Saves         A save that fails part-way no longer destroys the save
                that was in the slot.
  Screen        The menu reloads itself if it falls behind, so it cannot
                be left showing a game that has ended.
  Emulators     If one MAME or OpenBOR download fails, the next is tried.
  Stability     Fixes for rare crashes when settings change during a
                scan, and gamelist.xml cannot point artwork at files
                outside its system folder.

NEW IN 2.3.1
------------
Fixes sent in by nathanpalmer on GitHub.
  Power cuts    A cabinet switched off at the wall no longer risks losing
                its settings. Settings are saved in one safe step, and a
                settings file that cannot be read is kept, not replaced.
                The log no longer grows without limit on a cabinet that
                stays on for weeks.
  Save slots    Two games with the same file name in one system no longer
                share save slots. Saves made before this still load.
  Steam         After a Steam game has run, Steam could come up when you
                pressed Exit in another game. Jollycade now takes the
                screen back for the pause menu or the game.
  Updating      Update Emulators cannot be started twice at once. Fixed a
                rare crash when pressing Exit twice on a store game.
  First start   While Polycade's emulators are being copied, systems say
                Copying, not Needs setup.
  Starting up   Store games are found faster on PCs with empty card
                readers or lost network drives.
  Screensavers  With Polycade's server down, the screensaver pages no
                longer hang for a long time.

NEW IN 2.3.0
------------
  What's New    After an update, Jollycade shows what changed in the new
                version, once. Settings > General > What's New shows it
                again whenever you like.

NEW IN 2.2.0
------------
  Updates       Jollycade can update itself. About once a week it looks for
                a newer version and tells you when there is one. Choose
                Update and it downloads the new version, installs it and
                restarts. Settings > General > Updates has Check for Updates,
                the Update button, and Weekly Update Check to turn the
                weekly look off. See UPDATES below.

NEW IN 2.1.0
------------
All of it sent in by Jollycade's users (superpea and nathanpalmer on GitHub).
  Polycade art  On a Polycade, titles, descriptions, pictures, marquees and
                trailers that your own gamelist and artwork folders leave
                out come from the game list the Polycade app keeps. Arcade
                games show full names instead of set names. Read only. Off
                switch: "skipPolycadeGameList": true in config.json.
  Bezels        Arcade games show the bezels Polycade put on the cabinet.
  Tile Pictures Settings > Games > Tile Pictures: whole picture, or wide
                tiles filled edge to edge with the title on the picture.
  Scrolling     The game list uses small copies of large artwork, kept in
                data\thumbs, so holding the stick no longer stutters.
                Jollycade also uses less of the processor when idle.
  Marquees      A game's marquee can be a video (.mp4, .webm) or an animated
                picture (.gif, .webp). See "Moving marquees" below.
  Fixed         The Exit button locking up MAME games.
  Fixed         Console games not starting with CRT Look on.
  Fixed         Save, load, reset, exit and resume doing nothing on RetroArch
                games that have their own settings (override) file.
  Fixed         The cabinet looking frozen the first time a RetroArch game
                starts: Windows Firewall's question was hidden behind the
                game. Jollycade now brings it to the front.

NEW IN 2.0.0
------------
  Collections   A new entry in the side bar. Two Players, Four Players,
                Beaten, and one tile per genre in your library, built from
                your gamelist data. Surprise Me opens a random game.
  More          On every game page. Mark as Beaten, Controls, Manual, and
                Hide This Game.
  Hide          Hide single games (More, Hide This Game) and whole systems
                (Settings > Games > Show or Hide Systems). Hidden things
                leave every list, attract mode included. Nothing is deleted.
                Settings > Games > Hidden Games brings a game back.
  Lock          Settings > General > Lock. A code of four stick moves keeps
                Settings shut, and with it everything that hides, resets,
                updates or closes Jollycade. It stays open for ten minutes
                after the code. This is a kid and guest lock, not security:
                if the code is lost, delete "lockCode" from data\state.json.
  Controls      A card showing what each panel button does in this game,
                for NES, SNES, Genesis, Master System, Game Gear, Game Boy,
                GBA, PC Engine, PlayStation and Neo Geo. It reads your
                RetroArch controller maps. On the game page and the pause menu.
  Manual        If a game has a manual (a PDF or picture named like the ROM
                in a "manuals" folder next to it), it opens from the game
                page and the pause menu.
  Play time     The game page shows how long you have played, counted from
                this version on, and a Beaten badge on the tile.
  CRT Look      Settings > Emulators > CRT Look: off, light or heavy. Uses
                RetroArch's own CRT shaders. Update Emulators downloads them
                if they are missing.
  Achievements  Settings > Emulators > Achievements turns RetroAchievements
                on. Sign In opens RetroArch, where you enter your user name
                and password; Jollycade never sees them. Hardcore Mode
                switches off save states and Resume while a game runs.
  Trackball     Settings > General > Trackball Navigation. Rolling a
                trackball or spinner moves through the menus, left button
                selects, right button goes back.
  Attract Speed Settings > Screensavers, when Attract Mode is on: normal,
                slow or fast.

Not in 2.0.0: per-game bezels and MAME high score tables. (2.1.0 shows Polycade's bezels.)

NEW IN 1.9.0
------------
Screensavers is now a grid of tiles, each showing its screensaver, with the
one in use first. The tile in focus plays. Marquee artwork gets the same
grid on cabinets with a marquee display.

On its first run Jollycade downloads every screensaver and marquee set from
Polycade's server in the background, so they are all on the machine and
switching is instant. It does this once. If it could not finish (no
internet), it tries again at the next start, and Settings > Screensavers >
Download All runs it by hand. They are stored in the screensaver folder
inside the Jollycade folder and can take a good deal of disk space.

New icon.

NEW IN 1.7: ATTRACT MODE AND THE MARQUEE DISPLAY
------------------------------------------------
Settings > Screensavers > Attract Mode, on or off. When it is on, an idle
cabinet scrolls through random games from your library on a wheel, showing
each game's video or picture. Press A to open the game on screen. Any other
button returns to the menu. While it is on it plays in place of the chosen
screensaver; turn it off and that screensaver comes back. It starts after
the same idle time.

Marquee display: only for cabinets with a second screen above the main one.
If Windows has a second display, Jollycade opens a window on it at start and
shows the marquee art of the game that is up: the one attract mode is on,
the one whose page is open, the one being played. A game with no marquee art
gets its name as a lit sign. Settings > Screensavers > Marquee Display turns
it off and on; the button is only there when a second display is found.
Game Marquees, next to it, chooses how a game's marquee is shown: "fill the
screen" (the default) runs it to the edges, "with a border" leaves a black
margin around it. Either way the whole picture is shown, so one that is not
the shape of the display still has black at two sides.
Moving marquees: a game can also have a video (.mp4, .webm) or an animated
picture (.gif, .webp). Put it next to the game's marquee picture under the
same name, or in a folder named "marquee" next to the ROM, named after the
ROM. It plays in a loop without sound. The still picture stays in use on the
game page, and on the marquee if the video fails.
Marquee artwork (new in 1.8.0): Settings > Screensavers > Marquee Artwork
lists Polycade's marquee decal sets. Choosing one downloads it from
Polycade's server into screensaver\marquee inside the Jollycade folder, and
the marquee display shows it whenever no game is up. Jollycade Sign goes
back to the plain name. The list only appears when a second display is found.

Nothing of the marquee is drawn on the main screen. A cabinet with one
screen gets attract mode without it. To stop Jollycade ever using a second
display, add "noMarqueeDisplay": true to config.json.

NEW IN 1.6.0: SETTINGS FOR POLYCADE CABINETS
--------------------------------------------
Settings is now split into sections, all of them usable from the control panel.

  Screensavers  Polycade's whole screensaver gallery, with a live preview.
                Choosing one downloads it from Polycade's server into
                screensaver\polycade inside the Jollycade folder. Also: game
                previews, your own files (drop videos or pictures into the
                screensaver folder), or whatever the Polycade app last
                downloaded. This needs the internet and Polycade's server;
                if either is missing the other choices still work.
  Controller    Test the Controls lights up every stick direction and button
                as Windows sees it. Connect a Controller opens Bluetooth.
                Edit Button Layout opens RetroArch on its own menu (Settings,
                Input, RetroPad Binds); press Exit to come back.
  Emulators     Update, plus Reset RetroArch, Reset MAME, Reset Controller
                Maps and Reset Save States. A reset never deletes anything:
                the current files are moved into a dated folder under backup.
  General       Start with Windows, menu sounds, Wi-Fi, sound, display,
                Windows Update, restart and shut down.
  Games         ROM folder, scan, assign folders, duplicates, and an
                Artwork group: art folder, box art, missing art, tile shape.

Not included: Polycade's marquee artwork for cabinets with a second screen,
player accounts, the Polycade game store, and commercial (coin) options.

It ships with no games, no BIOS files and no emulators. It uses the ROMs you already have.

INSTALL
  1. Run Jollycade.exe. Windows may warn that the publisher is unknown (the file is not
     code-signed): choose "More info" then "Run anyway".
  2. Follow the setup screens with the stick and the A button:
       - install to C:\Jollycade (or keep it where it is)
       - choose your ROM folder
       - download emulators (RetroArch, cores, MAME, OpenBOR) from their official sites
       - choose whether to fetch box art and whether Jollycade starts with Windows
  On a Polycade, Jollycade copies the RetroArch and MAME that Polycade already installed, so it
  works before anything is downloaded. Polycade's own software is not modified and keeps working.

ROM FOLDER LAYOUT
  One folder with a subfolder per system, for example:
      ROMs\snes\   ROMs\nes\   ROMs\psx\   ROMs\mame\   ROMs\genesis\
  Common names are understood ("Super Nintendo", "PS1", "Arcade", "Mega Drive", ...).
  Anything not recognised shows up under Settings > Assign Folders.
  If a gamelist.xml and artwork folders sit next to the ROMs (EmulationStation / Batocera
  style), titles, descriptions, box art, logos and preview videos are picked up automatically.
  On a Polycade, anything those leave out comes from the game list the Polycade app keeps
  (its titles, descriptions, artwork, marquees and trailers), so games Polycade already knows
  have art from the start and arcade games show their full names instead of set names like
  "1943". A game with no marquee there shows its logo or tile picture on the marquee display.
  Jollycade only reads that list. To turn it off, set "skipPolycadeGameList": true in
  config.json.
  Arcade games use the bezels Polycade downloaded, or any MAME artwork file named after the
  game (dkong.zip) in the folder that holds Polycade's emulators folder.

YOUR OWN ARTWORK
  Settings > Games > Art Folder points Jollycade at a folder of artwork you chose yourself, away
  from the ROMs. It is off until you pick one. What is in it wins over all other art:
      Art\arcade\images\dkong.png      tile picture, still (.png, .jpg, .webp) or moving (see TILE PICTURES)
      Art\arcade\marquees\dkong.png    marquee, still (the same) or moving (.mp4, .webm, .gif, .webp)
      Art\arcade\videos\dkong.mp4      preview clip (.mp4, .webm)
      Art\arcade\bezels\dkong.zip      bezel, a MAME artwork file (arcade games only)
  Name the system folder after the folder the ROM is in, and each file after the ROM. A Steam
  game goes by its app id: Art\steam\marquees\2328760.png. Moving marquees and bezels show up
  the next time the game does; for the rest, choose Scan for Games.
  If a scraper such as Skraper fills this folder, keep what you picked by hand in a folder named
  "extra" inside it, laid out the same way (Art\extra\arcade\marquees\dkong.png). It is looked in
  first, and scrapers may clear the folders next to their own.
  Jollycade only reads the art folder. In config.json it is "artFolder".

MISSING ART FROM STEAMGRIDDB
  Settings > Games > Find Missing Art looks up the games that have no marquee or tile picture
  on SteamGridDB (steamgriddb.com), a free community art site. It needs your own API key: make
  an account there and copy the key from Preferences > API. Then choose Settings > Games >
  SteamGridDB Key and type it or paste it with Ctrl+V (the cabinet's keyboard is the easy way).
  Jollycade checks the key with SteamGridDB and saves it only when it is accepted.
  The key is kept as plain text in steamgriddb-key.txt in the Jollycade folder. You can also
  make that file by hand, with the key on its own line.
  A marquee is made from the game's widest SteamGridDB picture, cut to the marquee's shape, with
  the game's logo over it; with no picture, the logo alone on black. Tile pictures are the wide
  kind Polycade uses. What is found goes in data\art\found, laid out like the art folder, and
  only fills gaps: every other kind of art wins over it, and nothing is replaced or deleted. A
  game SteamGridDB has nothing for is asked about again after 30 days. With Download Box Art on,
  console covers are left to it, and SteamGridDB is asked only when it has none. Delete data\art\found
  to start over.
  A lookup takes about three quarters of a second a game, so a library of thousands takes hours.
  It says how long before it starts and runs in the background. Choose Find Missing Art again to
  stop it: what it has found is kept, and the next run carries on with the rest.
  If Jollycade is closed, updates itself or loses power while a lookup is running, the lookup
  carries on by itself a few seconds after Jollycade next starts, from where it had got to.
  Only Stop ends it early.

  Artcade (off until you turn it on in Settings > Games > Artcade Art) is a collection of
  arcade marquees, bezels and tile pictures that Polycade owners share for the community art
  downloader. Other owners run it, not Jollycade or Polycade, and its art is not checked. With
  it on, Find Missing Art looks there first and SteamGridDB fills what is still missing. Arcade
  art is matched by the exact MAME set name, other systems by the exact title; marquees are
  fitted whole onto the 1920x360 shape. Bezels, for games MAME runs, go in data\art\found too
  and are only used when no other artwork file is found. A game Artcade has nothing more for
  is asked about again after 30 days.

CHOOSE ART FOR ONE GAME
  Open a game and choose Choose Art. It shows every tile picture, marquee and (for arcade games
  MAME runs) bezel Jollycade has for that game: your Art Folder, what came with the ROMs,
  Polycade's own, what Find Missing Art saved, a box art cover. Then it asks SteamGridDB, and
  Artcade if you turned it on, what else there is, and adds those to the rows. Choose one and it
  becomes the game's art. The one marked Automatic is what Jollycade picks by itself: choose it
  to go back.
  A choice is a copy kept in data\art\chosen, laid out like the art folder, and it wins over
  every other source. Nothing else is changed or deleted. SteamGridDB needs your key and finds a
  game under its exact name, or the same words in another order; when it has several games of
  that name, art from each is shown with its year. When it has none, Choose Art shows the nearest
  games its search offers, each under SteamGridDB's own name, so check the name before you choose.
  Find Missing Art never takes art on a near name. With no key and Artcade off, only what is on the cabinet shows.
  With a lock set, Choose Art asks for the code.

GUIDEBOOKS
  Open a game and choose Guidebook. Jollycade asks the Internet Archive (archive.org) what it
  has for the game: the manual collections people have put there for each system, and the
  archive's own search, which also finds strategy guides and single booklets. Each result is
  listed under its own name with where it comes from and its size. Choose one and it is fetched
  and opened to read: Previous Page and Next Page turn the pages, and so do the bumpers. Each
  page is fitted to the screen, two side by side when the pages are upright. Save keeps it, and the game's
  page shows Read Guidebook from then on, with Guidebook on the pause menu while you play.
  A game filed under an odd name may find nothing: Search Other Words takes a few words typed on
  the screen or a keyboard. Results marked as going by another name are near matches, so check
  the name. Find Another, in the reader, goes back to the search, and Remove Saved Guidebook
  deletes the saved copy.
  A saved guidebook is a PDF in data\guides, in a folder named like the system's ROM folder and
  named like the ROM. A manual you put in a "manuals" folder next to the ROMs still works, and
  a saved guidebook is shown ahead of it. Only PDFs are kept, up to 256 MB, and only from
  archive.org. Nothing is looked up until you choose Guidebook, one game at a time. With a
  lock set, finding one asks for the code. Store games (Steam, Xbox, GOG) have no Guidebook.

APPLE II AND IIGS
  Disks go in ROM folders called apple2 (dsk, do, po, nib, woz or zip) and apple2gs (2mg, po, woz
  or zip). MAME runs them, and needs the computer's own ROMs in its roms folder: apple2ee.zip with
  a2diskiing.zip, d2fdc.zip and votrsc01a.zip, or apple2gs.zip. They are copyrighted, so Jollycade
  does not download them. If Polycade's MAME folder has them they are used from there.
  The stick and buttons A and B are the Apple's joystick. X types Space, Y and Start type Return,
  the bumpers 1 and 2, and Back Esc; a keyboard works too. On the IIGS the stick and button A are
  also its mouse, and so is a trackball. A second pad, XInput or an ordinary USB one, is the
  second joystick on both; the Polycade Yoke never is. Each Apple II game keeps its own resume
  point. IIGS games always start from the beginning, as MAME can't resume
  them. Games that are typed, like adventures, need the keyboard.
  Many games ask a few questions before they start. A file called computers.json next to
  Jollycade.exe can answer them, and change the keys, for one game:
    {"apple2": {"Some Game": {"start": ["14 Space", "20 button 1"],
                              "keys": {"left": "left", "right": "right", "a": "Space"}}}}
  "start" is what to press and when, in seconds after the Apple is switched on: a key, Ctrl- and
  a key, button 1 or 2, mouse button (IIGS), or stick left, right, up, down or center. The disk
  loads at full speed with the sound off until the last one. "keys" says what up, down,
  left, right, a, b, x, y, lb, rb, back and start type; "" is nothing. "mouse" is how fast the
  stick moves the IIGS mouse, 1 to 255; it is 8 unless you say otherwise.
  Some two-player games, like One on One, read the second player's button as the Apple's button 2,
  as with a pair of paddles. "pad2": true gives the second pad's buttons that job instead of B.

CABINET AND KEYBOARD LIGHTS
  Settings > General > Cabinet Lights works the LED strip on the back of the cabinet, the one the
  Lotus Lantern or Magic Lantern phone app controls. The strip's controller has no wire to the
  PC, so Jollycade talks to it the way the phone does, over Bluetooth.
  The first time, choose Find the Lights. Jollycade listens for a few seconds and lists the light
  controllers in range (on a Polycade the name is usually ELK-BLEDOB or ELK-BLEDOM). Close the
  phone app first: the controller talks to one thing at a time, and while the phone holds it, it
  does not show up. After that the page has On and Off, ten colors, five brightness steps, the
  controller's own moving effects and their speed.
  The controller cannot be asked what it is showing, so the page shows what Jollycade last sent.
  If the lights do not respond, or do the wrong thing, try another Controller Type: controllers
  of this family take slightly different commands and go by similar names. Nothing uses
  Bluetooth until you open Cabinet Lights.
  Keyboard Lights lists the backlit keyboard's own shortcuts (Fn + K and the rest, the label
  from under the keyboard). The keyboard works its lights by itself and Windows never sees the
  Fn key, so no program can press them for you.

CONTROLS
  Stick     move                 A   select            B   back
  X         search               Y   favorite          Start   settings
  LB / RB   previous / next letter                     LT / RT   page up / down
  In a game: press Exit (the Home/guide button), or hold Start + Select for a second, to open
  the pause menu: Return to Game, Save State (4 slots), Load State, Restart Game, Exit Game.
  A keyboard works too: arrows, Enter, Esc, / to search, F to favorite.
  Shift and a letter jumps to the first game under that letter.
  In a RetroArch game, Esc does not quit (the Exit button sends it on some cabinets). Without
  a control panel, F1 opens RetroArch's own menu, which can close the game.

SYSTEMS
  The Systems screen is sorted A to Z. Push up from the top row to switch between "A to Z" and
  "Most Games"; the choice is remembered.
  Each system tile shows a picture: your own file from a "systems" folder next to Jollycade.exe,
  named after the system's folder id (snes.png, psx.jpg, mame.png ...), else the platform logo
  Polycade keeps on the PC if it is installed, else a plain drawing of the kind of machine.
  No console logos ship inside Jollycade.

SAVES
  Exiting through the pause menu saves automatically; the game then offers Resume and
  Start Over. Manual save slots are per game. Arcade (MAME) games support Resume only.
  Save State writes one of 4 slots and confirms on screen once the file exists. Load State is in
  the same pause menu, and "Load a Save State" appears on the game's page when a slot is filled.
  Everything is stored in the saves folder next to Jollycade.exe.

TILE PICTURES
  Settings > Games > Tile Pictures chooses how game tiles show their art. "Whole picture" fits all
  of it inside the tile. "Fill the tile" uses wide tiles covered edge to edge, with the title on
  the picture, which suits wide art such as Polycade's and Steam's. Upright box art is still shown
  whole.
  Settings > Games > Moving Tiles lets tiles move. "Highlighted Game" plays the tile you stop on:
  its moving art, or its preview clip when it has none. "Every Game" plays all the moving art on
  screen, as Polycade's launcher does, and preview clips still only where you stop. Moving art goes
  in the images folder of your art folder: Art\arcade\images\dkong.gif (or .webp, .mp4, .webm),
  beside the still picture if there is one. An animated GIF renamed to .jpeg, the way Polycade
  owners share them, works as it is. Around 460 by 215 is plenty, and small files start faster.

UPDATES
  About once a week, and whenever you choose Settings > General > Check for Updates, Jollycade
  reads one small file from its page on GitHub that names the newest version. If that is newer
  than yours, a notice comes up the next time the menu is idle (never over a game), once for each
  new version. Later puts it off; the Update button stays in Settings > General.
  Update downloads the new version, checks the download against its published SHA-256, swaps
  Jollycade.exe and restarts. Games, saves, settings and emulators are not touched. The exe you
  were running is moved to backup\versions inside the Jollycade folder. To go back, close
  Jollycade and copy that file over Jollycade.exe. Only that one is kept: once the new version
  has started, copies left there by earlier updates are removed.
  With a lock set, Update asks for the code. Weekly Update Check: off stops the weekly look.
  After the restart a What's New screen lists the changes; Settings > General has it too.
  Versions before 2.2.0 cannot do this: replace their Jollycade.exe with the one from the zip.

DUPLICATES
  Regional and revision copies of a game are grouped and the best one is shown
  (USA > World > Europe > Japan, final over beta, newest revision). Nothing is ever deleted.
  "Other Versions" on a game, or Settings > Show All Versions, reveals the rest.

STEAM, XBOX AND GOG
  Games installed through Steam, the Xbox app (including Game Pass) and GOG show up by themselves
  as three extra systems, using the pictures those stores already keep on the PC. Jollycade starts
  them through their own store and comes back to the front when the game closes. The pause menu
  offers Return to Game and Exit Game for them; save states are for emulated games only.
  Jollycade does not sign in to any store. To leave these games out, set "skipPcStores": true in
  config.json.

MENU SOUNDS AND SCREENSAVER
  Each move in the menus plays the next note of a tune. On a cabinet with Polycade installed,
  Jollycade plays the note list Polycade itself uses; elsewhere it plays its own. A sounds.json of
  your own in the data folder replaces either, in the form {"sounds":[{"note":"C4","dur":200}]}.
  After three minutes without input the screensaver starts: your own pictures or videos from a
  "screensaver" folder next to Jollycade.exe, else, on a Polycade, Polycade's attract-mode media
  or previews of games from your library, else Jollycade's own. Any button wakes it. Both are
  switched in Settings.

  Jollycade's own screensavers are Warp, Neon Grid, Plasma, Vectors and Bounce. The menu draws
  them itself, so they are in the program, need no download and take no disk space. Settings >
  Screensavers picks one, or Jollycade Mix for all five in turn. They are on every cabinet.

TWO SETUPS
  The first time Jollycade starts it looks for Polycade's software on the PC and sets itself up
  one of two ways. It decides once and keeps the answer in data\state.json.
    A Polycade: Polycade's screensaver gallery and marquee decal sets (downloaded from Polycade's
    server), its platform logos and menu tune (read from Polycade's folders), its keyboard's light
    shortcuts, emulators copied from Polycade's install, and menu wording that speaks of Polycade.
    Any other PC: none of those. Jollycade asks nothing of Polycade's server, plays its own
    screensavers and tones, draws its own system tiles, downloads its emulators from their own
    projects, and the menu does not mention Polycade. Settings > General > About says which.
  To change it by hand, add "cabinet": "pc" or "cabinet": "polycade" to config.json and restart.

PLAYSTATION 2, PLAYSTATION 3 AND SWITCH
  These run in emulators of their own, not RetroArch: PCSX2, RPCS3 and Eden. Put games in
  ROM folders named ps2, ps3 and switch, then choose Settings > Emulators > Update Emulators.
  Each emulator is downloaded from its own project's release page into the emulators folder,
  only when the library has games for it, and keeps its settings and saves there. Updating
  one unpacks over the folder and leaves settings, saves, BIOS and keys in place.
  Jollycade never downloads a game, a PS2 BIOS, Switch keys or Switch firmware. What an
  emulator still needs is named on the game's page, with the folder:
    PS2     a BIOS from your own console, in emulators\pcsx2\bios
    PS3     PS3UPDAT.PUP, the system software file from playstation.com, in emulators\rpcs3
    Switch  prod.keys from your own Switch, in emulators\eden\user\keys
  PS2 games: .iso .bin .chd .cso and others (a .bin with its .cue needs no converting).
  PS3 games: .iso, or a .pkg, which is installed the first time it is started.
  Switch games: .nsp and .xci.
  The first start of a PS3 game spends some minutes compiling. Later starts do not.
  Controllers are written into each emulator before every game, for the pads connected at
  that moment, so connect a gamepad before starting. A change made inside an emulator to
  its controller settings, or to the settings Game Detail covers, lasts until the next game.
  Switch Game Detail (Settings > Emulators): Auto picks a level from the PC's processor and
  graphics. Fastest and Fast lower the resolution and scale it up, for graphics built into
  the processor. Balanced and Sharp are for a PC with a graphics card.
  A Nintendo Switch Pro Controller is read by Jollycade itself over Bluetooth. After it
  sleeps or is switched off it comes back listed by Windows but not working, on any PC.
  Jollycade notices, shows a message, removes it from Windows and pairs it again when you
  hold the small sync button on its top edge. The message shows on the menu, not over a game.

SYSTEMS THAT NEED MORE
  Settings lists every system as Ready or Setup, with the exact core or BIOS file it needs.
  Update Emulators fetches missing cores. BIOS files are copyrighted and are never downloaded.
  Settings > Emulators lists each system that is waiting on one under Needs a File From You.
  Choose it for the file's name, the other names that do instead, what the file is, and the
  folder it goes in. Open the Folder opens that folder in Windows (this part needs the mouse
  or keyboard). Copy the file in, come back and choose Check Again.

UNINSTALL
  Settings > Uninstall removes the Start menu shortcut and the startup entry and restores
  Polycade's startup entry. Then delete the Jollycade folder. Your ROMs are never touched.

WHAT IT CHANGES ON THE PC
  - its own folder (emulators, saves, cache, config.json)
  - a Start menu shortcut named Jollycade
  - when you choose Update: Jollycade.exe, README.txt and LICENSE.txt in its own folder
  - only if you turn on Start With Windows: a startup entry for Jollycade, and Polycade's startup
    shortcut is moved to backup\polycade-startup inside the Jollycade folder (moved back when you
    turn it off or uninstall)
  It reads, but never writes, the Polycade app's game list and artwork.
  It sends nothing about you anywhere. Network use: the emulator and box art downloads you
  ask for, the guidebooks you look for on the Internet Archive, Polycade's public screensaver list when you open Settings > Screensavers, and a
  weekly look at Jollycade's own page on GitHub for a newer version (Settings > General >
  Weekly Update Check turns that off).

KNOWN LIMITS
  - Developed on one Polycade cabinet and run on two.
  - Not every system has been play-tested. If a game will not start, data\last-run.log has
    the emulator's own output.
  - Never yet run on a PC that did not come with Polycade's software. It is written to: it
    downloads RetroArch, MAME and the rest itself and has its own menu tones and
    screensavers. Nobody has tried it. data\arcade.log says what it found.
  - OpenBOR support is experimental.
  - PS2, PS3 and Switch support is new in 3.0.0 and has run on one cabinet, with one game
    each. Two players in those games, and any gamepad that is neither an Xbox pad nor a
    Switch Pro Controller, are untried.

FILES
  config.json          ROM folder, art folder, emulator paths, download addresses
  steamgriddb-key.txt  your SteamGridDB API key, for Find Missing Art (only if you add it)
  computers.json       start keys and controls for Apple II games (only if you add it)
  data\state.json      favorites, play counts, preferences
  data\guides          guidebooks you saved, and the lists of what the manual collections hold
  data\arcade.log      short log
  Source code (Go + HTML/CSS/JS, MIT licence): https://github.com/SamMcRoberts/Jollycade
  Guidebook pages are drawn by Mozilla's pdf.js 3.11.174 (Apache 2.0 licence), built into the exe.
