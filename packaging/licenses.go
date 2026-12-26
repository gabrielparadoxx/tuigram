//go:build ignore

// Licenses writes the licenses of everything that ends up in the program, which have
// to come with it: go run packaging/licenses.go > THIRD-PARTY-LICENSES
package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var name = regexp.MustCompile(`(?i)^(licen[sc]e|copying|notice|patents)`)

func main() {
	log.SetFlags(0)
	users := map[string][]string{} // by the text of the license
	var texts []string
	add := func(who, path string) {
		b, err := os.ReadFile(path)
		if err != nil {
			log.Fatal(err)
		}
		text := strings.TrimSpace(strings.ReplaceAll(string(b), "\r\n", "\n"))
		if users[text] == nil {
			texts = append(texts, text)
		}
		if !slices.Contains(users[text], who) {
			users[text] = append(users[text], who)
		}
	}

	found := map[string]bool{}
	for _, system := range []string{"linux", "darwin", "freebsd"} {
		c := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}\t{{.Dir}}\t{{$.Dir}}{{end}}{{end}}", ".")
		c.Env = append(os.Environ(), "GOOS="+system, "GOARCH=amd64", "CGO_ENABLED=0")
		c.Stderr = os.Stderr
		out, err := c.Output()
		if err != nil {
			log.Fatal(err)
		}
		for line := range strings.Lines(string(out)) {
			part := strings.Split(strings.TrimSpace(line), "\t")
			if len(part) != 3 {
				continue
			}
			// A folder inside can have a license of its own.
			for dir := part[2]; ; dir = filepath.Dir(dir) {
				files, err := os.ReadDir(dir)
				if err != nil {
					log.Fatal(err)
				}
				for _, f := range files {
					if !f.IsDir() && name.MatchString(f.Name()) && !strings.HasSuffix(f.Name(), ".go") {
						add(part[0], filepath.Join(dir, f.Name()))
						found[part[0]] = found[part[0]] || dir == part[1]
					}
				}
				if dir == part[1] {
					break
				}
			}
			if !found[part[0]] {
				log.Fatal(part[0], " has no license")
			}
		}
	}
	add("The names of emojis, from Unicode's emoji-test.txt", "internal/emoji/LICENSE-UNICODE")

	fmt.Println("tuigram contains the work of others. These are their licenses. Go and its standard\nlibrary have the same one as golang.org/x/sys.")
	for _, text := range texts {
		slices.Sort(users[text])
		fmt.Printf("\n%s\n%s\n%s\n\n%s\n", strings.Repeat("=", 80), strings.Join(users[text], "\n"), strings.Repeat("=", 80), text)
	}
}
