// Command retake-video breaks down launch films. See docs/spec/retake-video-v1.md.
package main

import (
	"os"

	"github.com/hoangvu12/retake-video/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
