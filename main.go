// FluxProbe — terminal load testing tool with a colorful TUI.
//
// Created by Gaurav Patil. Released under the MIT license.
package main

import (
	"fmt"
	"os"

	"github.com/gauravpatil97886/fluxprobe/cmd"
)

func main() {
	if err := cmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "fluxprobe:", err)
		os.Exit(1)
	}
}
