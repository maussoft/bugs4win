// Command genicon renders the application icon, winres/icon.svg, with
// Inkscape into the PNG files that go-winres puts in the executable and
// release.sh packs into the installer icon. It also makes the other icons
// of the notification area from it: the same bug in red, shown while there
// are crashes to look at, and both with an orange dot, shown while there
// are new replies on the user's issues.
//
// Run from the repository root (needs inkscape):
//
//	go run ./tools/genicon
package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const svg = "winres/icon.svg"

// The two colours of the gradient in icon.svg, and what replaces them.
var blue = [2]string{"#5B9BFF", "#2563EB"}

var red = [2]string{"#FF8A7A", "#DC2626"}

// badge is the dot for new replies, drawn over the top right corner.
const badge = `<circle cx="196" cy="60" r="54" fill="#F97316" stroke="#FFFFFF" stroke-width="14"/>`

var trayIcons = []int{48, 32, 24, 20, 16}

var variants = []struct {
	name   string
	colors [2]string
	badge  bool
	sizes  []int // 256 is the file without a number
}{
	{"icon", blue, false, []int{256, 48, 32, 24, 20, 16}},
	{"alert", red, false, trayIcons},
	{"reply", blue, true, trayIcons},
	{"alertreply", red, true, trayIcons},
}

func main() {
	src, err := os.ReadFile(svg)
	if err != nil {
		log.Fatal(err)
	}
	tmp, err := os.MkdirTemp("", "genicon")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(tmp)
	for _, v := range variants {
		text := string(src)
		for i, c := range blue {
			if !strings.Contains(text, c) {
				log.Fatalf("%s: colour %s not found", svg, c)
			}
			text = strings.ReplaceAll(text, c, v.colors[i])
		}
		if v.badge {
			text = strings.Replace(text, "</svg>", badge+"\n</svg>", 1)
		}
		in := filepath.Join(tmp, v.name+".svg")
		if err := os.WriteFile(in, []byte(text), 0o644); err != nil {
			log.Fatal(err)
		}
		for _, size := range v.sizes {
			out := fmt.Sprintf("winres/%s%d.png", v.name, size)
			if size == 256 {
				out = fmt.Sprintf("winres/%s.png", v.name)
			}
			px := fmt.Sprint(size)
			cmd := exec.Command("inkscape", in, "--export-type=png", "--export-filename="+out, "-w", px, "-h", px)
			if b, err := cmd.CombinedOutput(); err != nil {
				log.Fatalf("inkscape: %v\n%s", err, b)
			}
		}
	}
}
