// Package machiot embeds the firmware sources and fwbuild, so machiotd --desktop can build
// firmware (loop deploys, the Firmware tab) without a checkout of this repository.
package machiot

import "embed"

// Sources holds firmware/ (what a build needs) and fwbuild/*.py, at their repository paths.
//
//go:embed firmware/platformio.ini firmware/certs firmware/lib firmware/scripts firmware/src fwbuild/*.py
var Sources embed.FS

// LoopDoc is docs/loop.md. The MCP tool loop_guide serves its format sections.
//
//go:embed docs/loop.md
var LoopDoc string
