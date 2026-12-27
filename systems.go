package main

// System describes one ROM folder: how its games are found and launched.
type System struct {
	ID     string   `json:"id"`     // folder name under a ROM root
	Name   string   `json:"name"`   // display name
	Emu    string   `json:"emu"`    // retroarch | mame | openbor | pcsx2 | rpcs3 | eden (see standalone.go) | pc (a game store, not a ROM folder)
	Cores  []string `json:"cores"`  // libretro core names, in order of preference
	Ext    []string `json:"ext"`    // launchable file extensions
	BIOS   []string `json:"bios"`   // files the core needs in RetroArch's system dir (any one of each "a|b" group)
	Family string   `json:"family"` // systems sharing a family are de-duped against each other in "All games"
	Arcade bool     `json:"arcade"` // short rom names: titles come from gamelist.xml
	Rank   int      `json:"-"`      // preference inside a family (higher wins)
	Depth  int      `json:"-"`      // how many folder levels to scan
	Note   string   `json:"note,omitempty"`

	// a computer MAME runs (mamecomp.go): the machine, what comes before the disk on its command
	// line, and its keyboard. BIOS then names files in MAME's roms folder
	Machine string                `json:"-"`
	Media   []string              `json:"-"`
	Keys    map[string]machineKey `json:"-"`
	Mouse   bool                  `json:"-"` // it has a mouse, which comes before its joysticks
	// NoResume: MAME can't put this computer back where it was. The IIGS crashes when it starts from a
	// saved state, and its disk drive is left waiting for good.
	NoResume bool `json:"-"`
}

// romSet: MAME runs the file itself, an arcade set, so artwork and bezels go by its name.
func (s *System) romSet() bool { return s != nil && s.Emu == "mame" && s.Machine == "" }

var zipExt = []string{"zip", "7z"}

func z(more ...string) []string { return append(append([]string{}, zipExt...), more...) }

var systems = []System{
	{ID: "mame", Name: "Arcade (MAME)", Emu: "mame", Ext: z(), Family: "arcade", Arcade: true, Rank: 1, Depth: 2},
	{ID: "fbneo", Name: "Arcade (FinalBurn Neo)", Emu: "retroarch", Cores: []string{"fbneo", "fbalpha2012"}, Ext: z(), Family: "arcade", Arcade: true, Rank: 2},
	{ID: "cps1", Name: "Capcom Play System", Emu: "retroarch", Cores: []string{"fbneo", "fbalpha2012", "fbalpha2012_cps1"}, Ext: z(), Family: "arcade", Arcade: true, Rank: 3},
	{ID: "neogeo", Name: "Neo Geo", Emu: "retroarch", Cores: []string{"fbneo", "fbalpha2012", "fbalpha2012_neogeo"}, Ext: z(), Family: "arcade", Arcade: true, Rank: 3, Note: "needs neogeo.zip in the neogeo folder"},
	{ID: "naomi", Name: "Sega NAOMI", Emu: "retroarch", Cores: []string{"flycast"}, Ext: z("lst", "dat", "bin"), BIOS: []string{"dc/naomi.zip"}, Arcade: true},
	{ID: "atomiswave", Name: "Atomiswave", Emu: "retroarch", Cores: []string{"flycast"}, Ext: z("lst", "dat", "bin"), BIOS: []string{"dc/awbios.zip"}, Arcade: true},
	{ID: "nes", Name: "Nintendo (NES)", Emu: "retroarch", Cores: []string{"nestopia", "mesen", "fceumm"}, Ext: z("nes", "unf", "unif")},
	{ID: "nesh", Name: "NES Hacks", Emu: "retroarch", Cores: []string{"nestopia", "mesen", "fceumm"}, Ext: z("nes", "unf", "unif")},
	{ID: "fds", Name: "Famicom Disk System", Emu: "retroarch", Cores: []string{"nestopia", "mesen", "fceumm"}, Ext: z("fds"), BIOS: []string{"disksys.rom"}},
	{ID: "snes", Name: "Super Nintendo (SNES)", Emu: "retroarch", Cores: []string{"snes9x", "bsnes"}, Ext: z("smc", "sfc", "swc", "fig")},
	{ID: "n64", Name: "Nintendo 64", Emu: "retroarch", Cores: []string{"mupen64plus_next", "parallel_n64"}, Ext: z("n64", "z64", "v64"), Depth: 2},
	{ID: "gb", Name: "Game Boy", Emu: "retroarch", Cores: []string{"gambatte", "mgba", "sameboy"}, Ext: z("gb")},
	{ID: "gbc", Name: "Game Boy Color", Emu: "retroarch", Cores: []string{"gambatte", "mgba", "sameboy"}, Ext: z("gbc", "gb")},
	{ID: "gba", Name: "Game Boy Advance", Emu: "retroarch", Cores: []string{"mgba", "vba_next", "vbam"}, Ext: z("gba")},
	{ID: "nds", Name: "Nintendo DS", Emu: "retroarch", Cores: []string{"desmume2015", "desmume", "melonds"}, Ext: z("nds")},
	{ID: "switch", Name: "Nintendo Switch", Emu: "eden", Ext: []string{"nsp", "xci", "nro"}, Depth: 2, Note: "runs in Eden, with the keys from your own Switch"},
	{ID: "virtualboy", Name: "Virtual Boy", Emu: "retroarch", Cores: []string{"mednafen_vb"}, Ext: z("vb", "vboy")},
	{ID: "gameandwatch", Name: "Game & Watch", Emu: "retroarch", Cores: []string{"gw"}, Ext: z("mgw")},
	{ID: "genesis", Name: "Sega Genesis", Emu: "retroarch", Cores: []string{"genesis_plus_gx", "picodrive"}, Ext: z("md", "gen", "bin", "smd"), Family: "genesis", Rank: 3},
	{ID: "megadrive", Name: "Sega Mega Drive", Emu: "retroarch", Cores: []string{"genesis_plus_gx", "picodrive"}, Ext: z("md", "gen", "bin", "smd"), Family: "genesis", Rank: 2},
	{ID: "megadrive-japan", Name: "Mega Drive (Japan)", Emu: "retroarch", Cores: []string{"genesis_plus_gx", "picodrive"}, Ext: z("md", "gen", "bin", "smd"), Family: "genesis", Rank: 1},
	{ID: "genh", Name: "Genesis Hacks", Emu: "retroarch", Cores: []string{"genesis_plus_gx", "picodrive"}, Ext: z("md", "gen", "bin", "smd")},
	{ID: "mastersystem", Name: "Sega Master System", Emu: "retroarch", Cores: []string{"genesis_plus_gx", "picodrive"}, Ext: z("sms")},
	{ID: "gamegear", Name: "Sega Game Gear", Emu: "retroarch", Cores: []string{"genesis_plus_gx"}, Ext: z("gg")},
	{ID: "sg-1000", Name: "Sega SG-1000", Emu: "retroarch", Cores: []string{"genesis_plus_gx", "bluemsx"}, Ext: z("sg")},
	{ID: "sega32x", Name: "Sega 32X", Emu: "retroarch", Cores: []string{"picodrive"}, Ext: z("32x")},
	{ID: "segacd", Name: "Sega CD", Emu: "retroarch", Cores: []string{"genesis_plus_gx", "picodrive"}, Ext: []string{"chd", "cue", "iso"}, BIOS: []string{"bios_CD_U.bin|bios_CD_E.bin|bios_CD_J.bin"}, Depth: 2},
	{ID: "dreamcast", Name: "Sega Dreamcast", Emu: "retroarch", Cores: []string{"flycast"}, Ext: []string{"chd", "gdi", "cdi", "cue"}, Depth: 2, Note: "dc/dc_boot.bin is optional"},
	{ID: "psx", Name: "PlayStation", Emu: "retroarch", Cores: []string{"pcsx_rearmed", "swanstation", "mednafen_psx_hw", "mednafen_psx"}, Ext: []string{"chd", "pbp", "cue", "m3u"}, Depth: 2, Note: "a scph*.bin BIOS in the system folder improves compatibility"},
	{ID: "ps2", Name: "PlayStation 2", Emu: "pcsx2", Ext: []string{"iso", "bin", "img", "mdf", "chd", "cso", "zso", "gz"}, Depth: 2, Note: "runs in PCSX2 and needs a PS2 BIOS from your own console"},
	{ID: "ps3", Name: "PlayStation 3", Emu: "rpcs3", Ext: []string{"iso", "pkg"}, Depth: 2, Note: "runs in RPCS3 and needs Sony's PS3 system software file"},
	{ID: "psp", Name: "PlayStation Portable", Emu: "retroarch", Cores: []string{"ppsspp"}, Ext: []string{"cso", "iso", "pbp"}},
	{ID: "pspminis", Name: "PSP Minis", Emu: "retroarch", Cores: []string{"ppsspp"}, Ext: []string{"cso", "iso", "pbp"}},
	{ID: "pcengine", Name: "PC Engine", Emu: "retroarch", Cores: []string{"mednafen_pce_fast", "mednafen_pce"}, Ext: z("pce"), Family: "pce", Rank: 1},
	{ID: "tg16", Name: "TurboGrafx-16", Emu: "retroarch", Cores: []string{"mednafen_pce_fast", "mednafen_pce"}, Ext: z("pce"), Family: "pce", Rank: 2},
	{ID: "sgfx", Name: "SuperGrafx", Emu: "retroarch", Cores: []string{"mednafen_supergrafx", "mednafen_pce"}, Ext: z("pce", "sgx")},
	{ID: "neocd", Name: "Neo Geo CD", Emu: "retroarch", Cores: []string{"neocd"}, Ext: []string{"chd", "cue"}, BIOS: []string{"neocd/neocd_z.rom|neocd/neocd.bin|neocd/front-sp1.bin|neocd/top-sp1.bin|neocd/neocd_f.rom|neocd/neocd_t.rom"}, Depth: 2},
	{ID: "ngp", Name: "Neo Geo Pocket", Emu: "retroarch", Cores: []string{"mednafen_ngp", "race"}, Ext: z("ngp", "ngc")},
	{ID: "ngpc", Name: "Neo Geo Pocket Color", Emu: "retroarch", Cores: []string{"mednafen_ngp", "race"}, Ext: z("ngc", "ngp")},
	{ID: "3do", Name: "3DO", Emu: "retroarch", Cores: []string{"opera"}, Ext: []string{"chd", "cue", "iso"}, BIOS: []string{"panafz1.bin|panafz10.bin|panafz10-norsa.bin|goldstar.bin|sanyotry.bin"}, Depth: 2},
	{ID: "atari2600", Name: "Atari 2600", Emu: "retroarch", Cores: []string{"stella", "stella2014"}, Ext: z("a26", "bin")},
	{ID: "atari5200", Name: "Atari 5200", Emu: "retroarch", Cores: []string{"a5200", "atari800"}, Ext: z("a52", "bin")},
	{ID: "atari7800", Name: "Atari 7800", Emu: "retroarch", Cores: []string{"prosystem"}, Ext: z("a78", "bin")},
	{ID: "atari800", Name: "Atari 800", Emu: "retroarch", Cores: []string{"atari800"}, Ext: z("xex", "atr", "atx", "cas", "car", "bin")},
	{ID: "atarilynx", Name: "Atari Lynx", Emu: "retroarch", Cores: []string{"handy", "mednafen_lynx"}, Ext: z("lnx")},
	{ID: "atarist", Name: "Atari ST", Emu: "retroarch", Cores: []string{"hatari"}, Ext: z("st", "stx", "msa", "ipf"), BIOS: []string{"tos.img"}, Depth: 2},
	{ID: "amiga", Name: "Commodore Amiga", Emu: "retroarch", Cores: []string{"puae"}, Ext: z("adf", "lha", "hdf", "ipf"), Note: "Kickstart ROMs in the system folder improve compatibility"},
	{ID: "amigacd32", Name: "Amiga CD32", Emu: "retroarch", Cores: []string{"puae"}, Ext: []string{"chd", "cue", "iso"}, Depth: 2},
	{ID: "c64", Name: "Commodore 64", Emu: "retroarch", Cores: []string{"vice_x64sc", "vice_x64"}, Ext: z("d64", "t64", "tap", "prg", "crt")},
	{ID: "amstradcpc", Name: "Amstrad CPC", Emu: "retroarch", Cores: []string{"cap32", "crocods"}, Ext: z("dsk", "sna", "cdt")},
	{ID: "amstradgx4000", Name: "Amstrad GX4000", Emu: "retroarch", Cores: []string{"cap32"}, Ext: z("cpr")},
	{ID: "zxspectrum", Name: "ZX Spectrum", Emu: "retroarch", Cores: []string{"fuse"}, Ext: z("tzx", "tap", "z80", "sna")},
	{ID: "msx", Name: "MSX", Emu: "retroarch", Cores: []string{"bluemsx", "fmsx"}, Ext: z("rom", "mx1", "dsk", "cas"), Note: "blueMSX needs its Machines and Databases folders in the system folder"},
	{ID: "msx2", Name: "MSX2", Emu: "retroarch", Cores: []string{"bluemsx", "fmsx"}, Ext: z("rom", "mx2", "dsk", "cas"), Note: "blueMSX needs its Machines and Databases folders in the system folder"},
	{ID: "coleco", Name: "ColecoVision", Emu: "retroarch", Cores: []string{"gearcoleco", "bluemsx"}, Ext: z("col", "rom"), BIOS: []string{"colecovision.rom"}},
	{ID: "intellivision", Name: "Intellivision", Emu: "retroarch", Cores: []string{"freeintv"}, Ext: z("int", "bin"), BIOS: []string{"exec.bin", "grom.bin"}},
	{ID: "odyssey", Name: "Odyssey 2", Emu: "retroarch", Cores: []string{"o2em"}, Ext: z("bin"), BIOS: []string{"o2rom.bin"}},
	{ID: "vectrex", Name: "Vectrex", Emu: "retroarch", Cores: []string{"vecx"}, Ext: z("vec", "bin")},
	{ID: "apple2", Name: "Apple II", Emu: "mame", Machine: "apple2ee", Media: []string{"-gameio", "joy", "-flop1"}, Keys: apple2Keys, Ext: z("dsk", "do", "po", "nib", "woz"), BIOS: []string{"apple2ee.zip|apple2e.zip"}},
	{ID: "apple2gs", Name: "Apple IIGS", Emu: "mame", Machine: "apple2gs", Media: []string{"-ramsize", "4M", "-gameio", "joy", "-mouse", "-flop3"}, Keys: appleGSKeys, Mouse: true, NoResume: true, Ext: z("2mg", "po", "woz"), BIOS: []string{"apple2gs.zip"}},
	{ID: "openbor", Name: "OpenBOR", Emu: "openbor", Ext: []string{"pak"}, Note: "needs OpenBOR.exe in C:\\Jollycade\\emulators\\openbor"},
	{ID: "steam", Name: "Steam", Emu: "pc", Family: "pc", Rank: 3},
	{ID: "xboxapp", Name: "Xbox", Emu: "pc", Family: "pc", Rank: 2},
	{ID: "gog", Name: "GOG", Emu: "pc", Family: "pc", Rank: 1},
}

var systemByID = func() map[string]*System {
	m := map[string]*System{}
	for i := range systems {
		s := &systems[i]
		if s.Family == "" {
			s.Family = s.ID
		}
		if s.Depth == 0 {
			s.Depth = 1
		}
		m[s.ID] = s
	}
	return m
}()

// arcade BIOS / device sets that are not games
var arcadeBIOS = map[string]bool{}

func init() {
	for _, n := range []string{"neogeo", "neocdz", "pgm", "decocass", "cvs", "skns", "stvbios", "naomi", "naomi2", "naomigd", "awbios", "hod2bios", "f355bios", "f355dlx", "airlbios", "isgsm", "megaplay", "megatech", "playch10", "nss", "cpzn1", "cpzn2", "taitofx1", "tps", "acpsx", "atpsx", "psarc95", "vspsx", "konamigx", "konamigv", "hng64", "crysbios", "nmk004", "ym2608", "qsound", "qsound_hle", "midssio", "namcoc69", "namcoc70", "namcoc75", "namcoc76", "ar_bios", "alg_bios", "3dobios", "aleck64", "atarisy1", "bubsys", "galpani3", "gp_110", "hikaru", "kviper", "lindbios", "maxaflex", "mk6nsw11", "nichidvd", "pgm2", "sys246", "sys256", "sys573", "tourvis", "triforce", "chihiro", "shtzone", "sfcbox", "iteagle", "allied", "coh1000a", "coh1000c", "coh1000t", "coh1000w", "coh1001l", "coh1002e", "coh1002m", "coh1002v", "coh3002c", "coh3002t", "sammymdl", "su2000", "tdoboot", "macsbios", "nichibutsu", "fgtbios", "bctvidbd", "v4bios", "jammabd"} {
		arcadeBIOS[n] = true
	}
}
