// Command profileheader writes the firmware's board profile header.
//
//	go run ./profiles/cmd/profileheader -o firmware/lib/IotCore/include/iot_board_profiles.h
package main

import (
	"flag"
	"log"
	"os"

	"github.com/machiot/machiot/profiles"
)

func main() {
	out := flag.String("o", "", "output path")
	flag.Parse()
	if *out == "" {
		log.Fatal("usage: profileheader -o <path>")
	}
	b, err := profiles.CHeader()
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		log.Fatal(err)
	}
}
