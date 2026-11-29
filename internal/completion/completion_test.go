package completion

import (
	"strings"
	"testing"
)

var forbiddenTokens = []string{"lumen", "cef", "slsteam-moon", "login", "proton", "--vanilla", "luatools.lua", "channel", "stable", "edge", "bleeding"}

func assertNoForbiddenTokens(t *testing.T, name, script string) {
	t.Helper()
	lower := strings.ToLower(script)
	for _, token := range forbiddenTokens {
		if strings.Contains(lower, token) {
			t.Errorf("%s completion must not contain %s", name, token)
		}
	}
}

func TestCompletions(t *testing.T) {
	bash := GenBashCompletion()
	if !strings.Contains(bash, "_stm_completions()") {
		t.Errorf("bash completion missing entrypoint function")
	}
	if !strings.Contains(bash, "complete -F _stm_completions stm") {
		t.Errorf("bash completion missing complete registration")
	}

	zsh := GenZshCompletion()
	if !strings.Contains(zsh, "#compdef stm") {
		t.Errorf("zsh completion missing #compdef header")
	}
	if !strings.Contains(zsh, "_stm()") {
		t.Errorf("zsh completion missing _stm entrypoint")
	}

	fish := GenFishCompletion()
	if !strings.Contains(fish, "complete -c stm") {
		t.Errorf("fish completion missing complete -c stm")
	}

	for _, cmd := range AllCommands {
		if !strings.Contains(bash, cmd) {
			t.Errorf("bash completion missing command: %s", cmd)
		}
		if !strings.Contains(zsh, "'"+cmd+":") {
			t.Errorf("zsh completion missing command: %s", cmd)
		}
		if !strings.Contains(fish, "-a "+cmd+" ") {
			t.Errorf("fish completion missing command: %s", cmd)
		}
	}

	assertNoForbiddenTokens(t, "bash", bash)
	assertNoForbiddenTokens(t, "zsh", zsh)
	assertNoForbiddenTokens(t, "fish", fish)
}

func TestHiddenCommandsAreNotAdvertised(t *testing.T) {
	all := strings.Join(AllCommands, " ")
	zsh := GenZshCompletion()
	fish := GenFishCompletion()

	for _, name := range []string{"status", "fix", "snapshot", "rollback", "launch-hook", "purge", "logs", "credits"} {
		if strings.Contains(all, name) {
			t.Errorf("AllCommands still contains hidden command: %s", name)
		}
		if strings.Contains(zsh, "'"+name+":") {
			t.Errorf("zsh completion still advertises hidden command: %s", name)
		}
		if strings.Contains(fish, "-a "+name+" ") {
			t.Errorf("fish completion still advertises hidden command: %s", name)
		}
	}
}

func TestCompletionFlags(t *testing.T) {
	bash := GenBashCompletion()
	zsh := GenZshCompletion()
	fish := GenFishCompletion()

	for _, token := range []string{"--copy -c --output -o --logs", "--status --fix", "--credits", "--64", "--foreground -f --fg", "--key --api-key --lang --force -f"} {
		if !strings.Contains(bash, token) {
			t.Errorf("bash completion missing flag group: %s", token)
		}
	}

	for _, token := range []string{"'-c[", "'-o[", "'--logs[", "'--status[", "'--fix[", "'--credits[", "'--64[", "'--key[", "'--api-key[", "'--lang[", "'--force[", "'--foreground["} {
		if !strings.Contains(zsh, token) {
			t.Errorf("zsh completion missing flag: %s", token)
		}
	}
	if !strings.Contains(zsh, "CURRENT == 1") {
		t.Error("zsh completion must use CURRENT == 1 for the first subcommand argument")
	}
	if strings.Contains(zsh, "CURRENT == 2") {
		t.Error("zsh completion has an off-by-one CURRENT check")
	}

	for _, token := range []string{"-l copy -s c", "-l output -s o", "-l logs", "-l status", "-l fix", "-l credits", "-l 64", "-l key -r", "-l api-key -r", "-l lang -r", "-l force -s f", "-l foreground -s f"} {
		if !strings.Contains(fish, token) {
			t.Errorf("fish completion missing flag: %s", token)
		}
	}
}
