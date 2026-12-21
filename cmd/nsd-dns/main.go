// Command nsd-dns is the standard modular Cloudflare-style DNS control plane for NSD.
package main

import (
	"github.com/zmide/nsd-dns-panel/cli"
	_ "github.com/zmide/nsd-dns-panel/modules/standard"
)

func main() {
	cli.Main()
}
