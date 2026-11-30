// Command loopheader writes the firmware's loop opcode header.
//
//	go run ./loopfmt/cmd/loopheader -o firmware/lib/IotCore/include/iot_loop_ops.h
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
