// Comando iptvscan: escáner IPTV local y autónomo.
package main

import (
	"os"

	"scanneriptv/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdin, os.Stderr))
}
