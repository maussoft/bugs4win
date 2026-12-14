// Command record records a program like bugs4win does, without its windows,
// to test package diag and package incident:
//
//	record -app note4win -exe C:\note4win.exe -say "Save does nothing" -out C:\out.zip
//
// It reads "mark" and "stop" from its standard input.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/maussoft/bugs4win/internal/apps"
	"github.com/maussoft/bugs4win/internal/record"
)

func main() {
	app := flag.String("app", "note4win", "name of the program")
	exe := flag.String("exe", "", "its executable, when it does not run")
	say := flag.String("say", "", "what is wrong")
	out := flag.String("out", "recording.zip", "the package")
	flag.Parse()
	s, err := record.Start(apps.App{Name: *app, Exe: *exe}, *say, true)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("recording")
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() && in.Text() != "stop" {
		if in.Text() == "mark" {
			s.Mark()
		}
	}
	begin := time.Now()
	r, err := s.Stop()
	if err != nil {
		log.Fatal(err)
	}
	if err := r.Zip(*out); err != nil {
		log.Fatal(err)
	}
	os.RemoveAll(r.Dir)
	fmt.Println("saved,", len(r.Steps)-1, "steps, in", time.Since(begin))
}
