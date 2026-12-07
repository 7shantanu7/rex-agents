package main

import "flag"

// parseArgs parses flags wherever they appear, before or after the
// subcommand and its arguments, and returns the non-flag arguments in order.
// Everything after a "--" is an argument, even if it starts with "-".
func parseArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	var after []string
	for i, a := range args {
		if a == "--" {
			args, after = args[:i], args[i+1:]
			break
		}
	}
	var rest []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return append(rest, after...), nil
		}
		rest = append(rest, args[0])
		args = args[1:]
	}
}
