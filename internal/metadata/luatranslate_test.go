package metadata

import (
	"strings"
	"testing"

	"stm/internal/luafile"
)

func TestTranslateLuaFileLockPolicy(t *testing.T) {
	key := strings.Repeat("a", 64)
	content := `addappid(620, 1, "` + key + `")
addappid(621, 1, "` + key + `")
addappid(999) -- Store DLC
setManifestid(621, "111")
addtoken(620, 987654321)
`
	file, err := luafile.ParseBytes("620_123.lua", []byte(content))
	if err != nil {
		t.Fatal(err)
	}

	unlocked := TranslateLuaFile(file, false)
	if unlocked == nil || unlocked.AppID != 620 || unlocked.AppKey != key {
		t.Fatalf("unexpected unlocked translation: %+v", unlocked)
	}
	if len(unlocked.ManifestIDs) != 0 {
		t.Fatalf("unlocked translation must not pin manifests: %v", unlocked.ManifestIDs)
	}
	if len(unlocked.DepotKeys) != 2 || len(unlocked.ExtraAppIDs) != 1 || unlocked.ExtraAppIDs[0] != 999 {
		t.Fatalf("unexpected translated depots: %+v", unlocked)
	}
	if unlocked.ExtraAppNames[999] != "Store DLC" {
		t.Fatalf("unexpected translated DLC names: %+v", unlocked.ExtraAppNames)
	}
	if got := unlocked.AppTokens[620]; got != "987654321" {
		t.Fatalf("unexpected translated token %q", got)
	}

	locked := TranslateLuaFile(file, true)
	if got := locked.ManifestIDs[621]; got != "111" {
		t.Fatalf("locked manifest = %q, want 111", got)
	}
}
