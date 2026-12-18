package cliargs

import (
	"flag"
	"testing"
)

func TestParseFlagsAfterPositional(t *testing.T) {
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	hourly := fs.Bool("hourly", false, "")
	zip := fs.String("zip", "", "")
	got, err := Parse(fs, []string{"51501", "-hourly"})
	if err != nil {
		t.Fatal(err)
	}
	if !*hourly || len(got) != 1 || got[0] != "51501" || *zip != "" {
		t.Fatalf("hourly=%v positionals=%v zip=%q", *hourly, got, *zip)
	}
}

func TestTerminator(t *testing.T) {
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	hourly := fs.Bool("hourly", false, "")
	got, err := Parse(fs, []string{"--", "-hourly"})
	if err != nil {
		t.Fatal(err)
	}
	if *hourly || len(got) != 1 || got[0] != "-hourly" {
		t.Fatalf("hourly=%v positionals=%v", *hourly, got)
	}
}
