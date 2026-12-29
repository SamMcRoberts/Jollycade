//go:build ignore

// Makes controls.txt, the list of which controllers each arcade game suits, from MAME's own
// record of every game's controls:
//
//	go run controls_gen.go mame0275.xml > controls.txt
//
// The xml is what "mame -listxml" prints, and is a download on MAME's releases page
// (mame0275lx.zip). MAME says what a game reads, which is most of the answer but not all of it: it
// has one word, stick, for a flight stick, a yoke and an analog joystick, and none for a joystick
// with a trigger. The lists below say the rest.
package main

import (
	"bufio"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

type machine struct {
	Name     string     `xml:"name,attr"`
	CloneOf  string     `xml:"cloneof,attr"`
	Source   string     `xml:"sourcefile,attr"`
	BIOS     string     `xml:"isbios,attr"`
	Device   string     `xml:"isdevice,attr"`
	Runnable string     `xml:"runnable,attr"`
	Mech     string     `xml:"ismechanical,attr"`
	Lists    []struct{} `xml:"softwarelist"`
	Input    *struct {
		Coins    string `xml:"coins,attr"`
		Controls []struct {
			Type string `xml:"type,attr"`
			Ways string `xml:"ways,attr"`
		} `xml:"control"`
	} `xml:"input"`
}

func words(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// Each list names a game by MAME's parent set; its clones follow it.
var (
	// Games made for a yoke, and the ones Polycade names for its own. Games with a steering
	// wheel that turns part way and a pedal are added by the rule in suits. A wheel that spins
	// freely (Super Sprint, APB) is a spinner's job, except in the last line's games, seen from behind
	// the car, which a yoke steers well too.
	yoke = words(`starwars esb jedi firefox stunrun hydra roadblst aburner aburner2 thndrbld gforce2 sharrier
		gloc strkfgtr sstrkfgt wingwar cybsled starblad nightstr xybots paperboy topland mlanding landgear landhigh
		ainferno alpilot alpilotj lockon solvalou swa swtrilgy airco22b aircomb f15se redbaron skytargt warpsped
		cischeat wrally sci dblaxle overdriv racingb f1gp f1gp2 wgp tail2nos enduror harddriv racedriv strtdriv hdrivair
		cntsteer groundfx roadriot motofren
		polepos polepos2 turbo buggyboy buggychl tx1 grchamp spdheat`)
	// joysticks with a trigger or a thumb button on a flight stick's handle
	flight8 = words(`tron dotron shollow zaxxon szaxxon gorf xenophob mplanets solarfox buckrog mach3 usvsthem zwackery futspy`)
	// MAME calls these sticks analog. They are 49-way joysticks, which any joystick stands in for.
	joystick = words(`archrivl pigskin sinistar blaster blitz blitz99 blitz2k nbashowt nbanfl nbagold gauntleg gauntdl`)
	// games whose controls MAME describes too loosely, with the letters of suits: Polycade's own lists differ here,
	// and are right. Lunar Lander has a thrust lever, Space Duel only buttons, Tutankham a second stick to shoot with.
	exact = map[string]string{"llander": "ba", "spacduel": "b", "tutankhm": "4d", "mario": "4"}
	// guns, instruments and rides that MAME reads as a stick, a wheel or a dial
	none = words(`term2 revx alien3 jpark spacegun othunder bbust2 gunblade bel tshoot triplhnt optiger optigersm rchase2
		sscope sscope2 botss claybust clayshoo mazerbla turrett vivdolls crackndj crakndj2 panicprk mawasunda aplarail pwrshovl
		dendego dendego2 dendego3 konamigt wfortune m79amb guts zombrvn thegrid`)
	notFlight = words(`720 tunhunt roadrunn mhavoc wseries mjleague dblplay strkzone basebal2 crgolf crgolfhi mastrglf`)
	notTrack  = words(`dotron`)
	spins     = words(`arkretrn puchicar`) // of Taito's F3 board, the games that came with a dial
)

// Boards whose games all report every control the board can take, and Konami's music games.
var (
	joyOnly = words(`dataeast/decocass.cpp taito/taito_f3.cpp`)
	music   = words(`konami/djmain.cpp konami/twinkle.cpp konami/firebeat.cpp konami/ksys573.cpp konami/bemani.cpp`)
)

// suits says which controllers a game suits, as letters in the order of controllerTypes.
func suits(m *machine, parent string) string {
	if s := exact[parent]; s != "" {
		return s
	}
	has, ways := map[string]bool{}, map[string]bool{}
	for _, c := range m.Input.Controls {
		has[c.Type] = true
		if c.Type == "joy" {
			ways[c.Ways] = true
		}
	}
	if none[parent] || music[m.Source] {
		return ""
	}
	if joyOnly[m.Source] {
		for _, t := range []string{"stick", "paddle", "dial", "trackball", "pedal"} {
			delete(has, t)
		}
		if spins[parent] {
			has["dial"] = true
		}
	}
	if notTrack[parent] {
		delete(has, "trackball")
	}
	out := map[byte]bool{}
	wheel := (has["paddle"] || has["dial"]) && has["pedal"]
	if has["trackball"] {
		out['t'] = true
	}
	if has["doublejoy"] || has["triplejoy"] {
		out['d'] = true
	}
	if has["dial"] || has["paddle"] && !wheel && !yoke[parent] {
		out['s'] = true
	}
	if has["paddle"] && wheel || yoke[parent] {
		out['y'] = true
	}
	if has["stick"] && !wheel && !joystick[parent] && !notFlight[parent] {
		out['a'] = true
	}
	// a joystick beside one of those is a second control, or the cocktail table's
	if has["joy"] && (len(out) == 0 || parent == "xybots") || has["stick"] && (joystick[parent] || notFlight[parent]) && len(out) == 0 {
		four := len(ways) > 0
		for w := range ways {
			four = four && (w == "4" || w == "3 (half4)")
		}
		if four {
			out['4'] = true
		} else {
			out['8'] = true
		}
	}
	if has["positional"] && (has["joy"] || has["stick"]) { // a joystick whose top turns
		out['s'] = true
	}
	if flight8[parent] {
		out['f'] = true
	}
	if len(out) == 0 && has["only_buttons"] {
		out['b'] = true
	}
	var s []byte
	for _, c := range []byte("4bdfas8ty") {
		if out[c] {
			s = append(s, c)
		}
	}
	return string(s)
}

func main() {
	f, err := os.Open(os.Args[1])
	if err != nil {
		panic(err)
	}
	groups, known := map[string][]string{}, map[string]bool{}
	d := xml.NewDecoder(bufio.NewReaderSize(f, 1<<20))
	for {
		t, err := d.Token()
		if err == io.EOF {
			break
		} else if err != nil {
			panic(err)
		}
		s, ok := t.(xml.StartElement)
		if !ok || s.Name.Local != "machine" {
			continue
		}
		var m machine
		if err := d.DecodeElement(&m, &s); err != nil {
			panic(err)
		}
		known[m.Name] = true
		if m.Input == nil || m.Input.Coins == "" || m.BIOS == "yes" || m.Device == "yes" || m.Runnable == "no" || m.Mech == "yes" || len(m.Lists) > 0 {
			continue
		}
		parent := m.CloneOf
		if parent == "" {
			parent = m.Name
		}
		if k := suits(&m, parent); k != "" {
			groups[k] = append(groups[k], m.Name)
		}
	}
	for _, l := range []map[string]bool{yoke, flight8, joystick, none, notFlight, notTrack, spins} {
		for n := range l {
			if !known[n] {
				fmt.Fprintln(os.Stderr, "no such set:", n)
			}
		}
	}
	var keys []string
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Println("# Made by controls_gen.go from MAME's -listxml. Do not edit: change the lists there and run it again.")
	for _, k := range keys {
		sort.Strings(groups[k])
		fmt.Println(k + " " + strings.Join(groups[k], " "))
	}
}
