package cli_test

import (
	"strings"
	"testing"

	"github.com/Ryong256/kanban/internal/cli"
	"github.com/Ryong256/kanban/internal/db"
	"github.com/Ryong256/kanban/internal/event"
)

func TestNotes_hides_engram_mirrors_unless_asked(t *testing.T) {
	d := db.OpenTest(t)
	for _, in := range []event.Insert{
		{Title: "[engram] fixed the parser", Source: "hook-post"},
		{Title: "shipped the someday list", Source: "manual"},
		{Title: "engram is not a prefix here", Source: "manual"},
	} {
		in.Type, in.Project = event.Note, "p"
		if _, err := event.Add(d, in); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) string {
		t.Helper()
		var out strings.Builder
		root := cli.NewTestRootWithOutput(d, &out, &out)
		if err := runKB(t, root, args...); err != nil {
			t.Fatalf("kb %s: %v", strings.Join(args, " "), err)
		}
		return out.String()
	}

	def := run("notes", "--all")
	if strings.Contains(def, "[engram]") {
		t.Errorf("kb notes shows engram mirrors by default:\n%s", def)
	}
	for _, want := range []string{"shipped the someday list", "engram is not a prefix here"} {
		if !strings.Contains(def, want) {
			t.Errorf("kb notes lost %q:\n%s", want, def)
		}
	}
	if with := run("notes", "--all", "--engram"); !strings.Contains(with, "[engram] fixed the parser") {
		t.Errorf("kb notes --engram omits the mirror:\n%s", with)
	}
}
