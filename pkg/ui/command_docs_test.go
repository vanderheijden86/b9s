package ui

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestCommandPromptGuide(t *testing.T) {
	const guidePath = "../../docs/USER_GUIDE.md"
	guide, err := os.ReadFile(guidePath)
	if err != nil {
		t.Fatal(err)
	}
	_, section, found := strings.Cut(string(guide), "\n## Command prompt\n")
	if !found {
		t.Fatalf("%s is missing the Command prompt section", guidePath)
	}
	section, _, _ = strings.Cut(section, "\n## ")
	_, table, found := strings.Cut(section, "\n| Command | Aliases | Effect |\n")
	if !found {
		t.Fatalf("%s is missing the Command prompt table", guidePath)
	}
	_, table, _ = strings.Cut(table, "\n") // Skip the table separator.

	canonical := make(map[string]bool)
	canonicalByCommand := make(map[Command]string)
	for _, name := range commandNames {
		command, err := ResolveCommand(name)
		if err != nil {
			t.Fatalf("resolve canonical command :%s: %v", name, err)
		}
		canonical[name] = true
		canonicalByCommand[command] = name
	}
	aliasOwners := make(map[string]string)
	for alias, command := range commandAliases {
		if !canonical[alias] {
			aliasOwners["`:"+alias+"`"] = canonicalByCommand[command]
			if canonicalByCommand[command] == "" {
				t.Errorf("alias :%s has no canonical command", alias)
			}
		}
	}

	commandCell := regexp.MustCompile("^`:([^\\s`]+)(?: [^`]+)?`$")
	rows := make(map[string]bool)
	documentedAliases := make(map[string]bool)
	for line := range strings.SplitSeq(table, "\n") {
		if !strings.HasPrefix(line, "|") {
			break
		}
		cells := strings.SplitN(line, "|", 4)
		if len(cells) != 4 {
			t.Fatalf("invalid Command prompt table row %q", line)
		}
		match := commandCell.FindStringSubmatch(strings.TrimSpace(cells[1]))
		if match == nil {
			t.Fatalf("invalid command cell %q", cells[1])
		}
		name := match[1]
		if !canonical[name] || rows[name] {
			t.Errorf("unexpected Command prompt table row for :%s", name)
		}
		rows[name] = true
		for alias := range strings.SplitSeq(strings.TrimSpace(cells[2]), ",") {
			alias = strings.TrimSpace(alias)
			if alias == "" {
				continue
			}
			if aliasOwners[alias] != name {
				t.Errorf("unexpected alias %s in the :%s row", alias, name)
				continue
			}
			documentedAliases[alias] = true
		}
	}
	for _, name := range commandNames {
		if !rows[name] {
			t.Errorf("Command prompt table is missing the :%s row", name)
		}
	}
	for alias, name := range aliasOwners {
		if !documentedAliases[alias] {
			t.Errorf("Command prompt table is missing alias %s in the :%s row", alias, name)
		}
	}
}
