// Command mission lists Claude Code sessions across Rex servers.
package main

import (
	"fmt"
	"os"
)

const usage = `mission: every Claude Code session on every Rex server

Usage:
  mission [--json]       list sessions
  mission watch          live list
  mission go NAME        jump to a session
  mission show NAME      print a session's screen
  mission dock|undock    add or remove the list pane in every tab
  mission doctor         check the setup
`

func main() {
	fmt.Fprint(os.Stderr, usage)
	os.Exit(2)
}
