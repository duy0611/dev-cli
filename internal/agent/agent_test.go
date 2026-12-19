package agent

import (
	"strings"
	"testing"
)

func TestLookup(t *testing.T) {
	got, err := Lookup("claude")
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if got.Binary != "claude" {
		t.Errorf("Binary = %q, want %q", got.Binary, "claude")
	}

	// Accepts the forms a shell passes in.
	for _, id := range []string{"CLAUDE", " claude "} {
		if _, err := Lookup(id); err != nil {
			t.Errorf("Lookup(%q) = %v, want it to resolve", id, err)
		}
	}
}

func TestLookupUnknownListsTheChoices(t *testing.T) {
	_, err := Lookup("nope")
	if err == nil {
		t.Fatal("Lookup of an unknown agent succeeded")
	}
	if !strings.Contains(err.Error(), "claude") {
		t.Errorf("error %q does not list the known agents", err)
	}
}

func TestCommandAppendsExtraArgs(t *testing.T) {
	a, err := Lookup("claude")
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}

	got := a.Command([]string{"--resume", "last"})
	want := []string{"claude", "--resume", "last"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("Command = %v, want %v", got, want)
	}

	if got := a.Command(nil); len(got) != 1 || got[0] != "claude" {
		t.Errorf("Command(nil) = %v, want just the binary", got)
	}
}

func TestIDsAreSorted(t *testing.T) {
	ids := IDs()
	if len(ids) == 0 {
		t.Fatal("no agents registered")
	}
	for i := 1; i < len(ids); i++ {
		if ids[i-1] > ids[i] {
			t.Fatalf("IDs are not sorted: %v", ids)
		}
	}
}

func TestACPAdapters(t *testing.T) {
	want := map[string]string{
		"claude":   "claude-agent-acp",
		"opencode": "opencode acp",
		"codex":    "codex-acp",
		"hermes":   "hermes acp",
		"goose":    "goose acp",
		"omp":      "omp acp",
	}
	for id, argv := range want {
		ag, err := Lookup(id)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(ag.ACP, " "); got != argv {
			t.Errorf("%s ACP = %q, want %q", id, got, argv)
		}
	}
}
