// Package cliargs parses flags that may appear before or after a positional
// argument, matching gowx v1. "--" still stops flag parsing.
package cliargs

import (
	"flag"
	"strings"
)

// FlagError is a flag-package failure that has already been printed
// (the error line and the usage text). -h is flag.ErrHelp underneath.
type FlagError struct{ Err error }

func (e FlagError) Error() string { return e.Err.Error() }
func (e FlagError) Unwrap() error { return e.Err }

// Parse collects positionals while allowing flags before or after them.
// The flag package stops at the first argument that is not a flag, so
// "51501 -hourly" needs a second parse of the leftover tokens.
func Parse(fs *flag.FlagSet, args []string) (positionals []string, err error) {
	toParse, afterTerminator := SplitAtTerminator(fs, args)
	for {
		if err := fs.Parse(toParse); err != nil {
			return nil, FlagError{Err: err}
		}
		rest := fs.Args()
		if len(rest) == 0 {
			break
		}
		positionals = append(positionals, rest[0])
		toParse = rest[1:]
	}
	return append(positionals, afterTerminator...), nil
}

// SplitAtTerminator splits args at a "--" that ends flag parsing.
// A "--" that is the value of a flag (-zip --) is not a terminator,
// which is how the standard flag package treats it.
func SplitAtTerminator(fs *flag.FlagSet, args []string) (before, after []string) {
	expectValue := false
	for i, a := range args {
		if expectValue {
			expectValue = false
			continue
		}
		if a == "--" {
			return args[:i], args[i+1:]
		}
		expectValue = takesValue(fs, a)
	}
	return args, nil
}

func takesValue(fs *flag.FlagSet, token string) bool {
	name, inline := flagName(token)
	if name == "" || inline {
		return false
	}
	f := fs.Lookup(name)
	if f == nil {
		return false
	}
	if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
		return false
	}
	return true
}

func flagName(token string) (name string, inline bool) {
	if len(token) < 2 || token[0] != '-' {
		return "", false
	}
	if strings.HasPrefix(token, "--") {
		name = token[2:]
	} else {
		name = token[1:]
	}
	if name == "" || name[0] == '-' || name[0] == '=' {
		return "", false
	}
	if before, _, ok := strings.Cut(name, "="); ok {
		return before, true
	}
	return name, false
}
