package main

import (
	"flag"
	"log"
	"os"

	"github.com/machiot/machiot/loopfmt"
)

func main() {
	out := flag.String("o", "", "output path")
	flag.Parse()
	if *out == "" {
		log.Fatal("usage: loopheader -o <path>")
	}
	if err := os.WriteFile(*out, loopfmt.CHeader(), 0o644); err != nil {
		log.Fatal(err)
	}
}
