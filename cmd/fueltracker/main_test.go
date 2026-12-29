package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestInvalidCommandExitsWithUsage(t *testing.T) {
	if os.Getenv("FUELTRACKER_TEST_MAIN") == "1" {
		os.Args = append([]string{"fueltracker"}, os.Args[3:]...)
		main()
		return
	}
	for _, args := range [][]string{nil, {"--help"}, {"typo"}, {"serve", "extra"}, {"migrate", "extra"}} {
		cmd := exec.CommandContext(t.Context(), os.Args[0], append([]string{"-test.run=^TestInvalidCommandExitsWithUsage$", "--"}, args...)...)
		cmd.Env = []string{"FUELTRACKER_TEST_MAIN=1"}
		out, err := cmd.CombinedOutput()
		if err == nil || cmd.ProcessState.ExitCode() != 2 || !strings.Contains(string(out), "usage:") {
			t.Fatalf("args %q returned %v: %s", args, err, out)
		}
	}
}
