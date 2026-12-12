package machiot

import "embed"

//go:embed firmware/platformio.ini firmware/certs firmware/lib firmware/scripts firmware/src fwbuild/*.py
var Sources embed.FS

//go:embed docs/loop.md
var LoopDoc string
