package luafile

import (
	"strings"
	"testing"
)

func TestParseBuildVariant(t *testing.T) {
	keyA := strings.Repeat("a", 64)
	keyB := strings.Repeat("b", 64)
	keyC := strings.Repeat("c", 64)
	content := `-- Generated with Luie
-- 3404260 - Dead as Disco
addappid(3404260, 1, "` + keyA + `")
addtoken(3404260, "18301152887639994116")
-- addappid(3404261, 1, "` + strings.Repeat("0", 64) + `")
addappid(3404261, 1, "` + keyB + `")
addappid(4647130)
-- setManifestid(3404261, "111")
setManifestid(3404261, "222", 1024) -- active
addappid(228989, 1, "` + keyC + `") -- (windows)
`

	f, err := ParseBytes("Downloads/3404260_26577163.lua", []byte(content))
	if err != nil {
		t.Fatal(err)
	}
	if f.AppID != 3404260 || f.BuildID != "26577163" {
		t.Fatalf("unexpected app/build: %d/%q", f.AppID, f.BuildID)
	}
	if len(f.SHA256) != 64 {
		t.Fatalf("unexpected sha256 %q", f.SHA256)
	}

	wantKeys := map[int]string{3404260: keyA, 3404261: keyB, 228989: keyC}
	keys := f.DepotKeys()
	if len(keys) != len(wantKeys) {
		t.Fatalf("unexpected depot keys: %v", keys)
	}
	for id, want := range wantKeys {
		if keys[id] != want {
			t.Fatalf("depot %d key = %q, want %q", id, keys[id], want)
		}
	}

	pins := f.ActivePins()
	if len(pins) != 1 || pins[3404261] != "222" {
		t.Fatalf("unexpected active pins: %v", pins)
	}
	if ids := f.ExtraAppIDs(); len(ids) != 1 || ids[0] != 4647130 {
		t.Fatalf("unexpected extra app IDs: %v", ids)
	}
	if got := f.AppTokens()[3404260]; got != "18301152887639994116" {
		t.Fatalf("unexpected token %q", got)
	}
}

func TestParseDLCCommentNames(t *testing.T) {
	key := strings.Repeat("a", 64)
	content := `addappid(620, 1, "` + key + `")
-- DLC's (no depot keys required)
addappid(2325280) -- Lies of P : Pre-Order Bonus
addappid(2325281) -- Lies of P: Prince of Krat Cosmetics Pack
-- Lies of P : Soundtrack (AppID: 1938420)
addappid(1938420)
addappid(1938421, 1, "` + key + `") -- (windows)
`

	f, err := ParseBytes("1627720.lua", []byte(content))
	if err != nil {
		t.Fatal(err)
	}
	names := f.AppNames()
	want := map[int]string{
		2325280: "Lies of P : Pre-Order Bonus",
		2325281: "Lies of P: Prince of Krat Cosmetics Pack",
		1938420: "Lies of P : Soundtrack",
	}
	if len(names) != len(want) {
		t.Fatalf("unexpected app names: %+v", names)
	}
	for id, name := range want {
		if names[id] != name {
			t.Fatalf("name for %d = %q, want %q", id, names[id], name)
		}
	}
}

func TestParseLegacyPinInfersDepot(t *testing.T) {
	keyA := strings.Repeat("a", 64)
	keyB := strings.Repeat("b", 64)
	content := `addappid(620, 1, "` + keyA + `")
addappid(621, 1, "` + keyB + `")
setManifestid("333")
`
	f, err := ParseBytes("620.lua", []byte(content))
	if err != nil {
		t.Fatal(err)
	}
	if pins := f.ActivePins(); len(pins) != 1 || pins[621] != "333" {
		t.Fatalf("unexpected inferred pins: %v", pins)
	}
}

func TestParseRejectsInvalidInput(t *testing.T) {
	t.Run("invalid active key", func(t *testing.T) {
		_, err := ParseBytes("620.lua", []byte(`addappid(620, 1, "NOT_A_KEY")`))
		if err == nil || !strings.Contains(err.Error(), "invalid depot key") {
			t.Fatalf("expected invalid depot key error, got %v", err)
		}
	})
	t.Run("ambiguous legacy pin", func(t *testing.T) {
		key := strings.Repeat("a", 64)
		content := `addappid(620, 1, "` + key + `")
addappid(621, 1, "` + key + `")
addappid(622, 1, "` + key + `")
setManifestid("333")
`
		_, err := ParseBytes("620.lua", []byte(content))
		if err == nil || !strings.Contains(err.Error(), "cannot infer depot") {
			t.Fatalf("expected ambiguity error, got %v", err)
		}
	})
	t.Run("binary content", func(t *testing.T) {
		_, err := ParseBytes("620.lua", []byte{'a', 0, 'b'})
		if err == nil || !strings.Contains(err.Error(), "binary data") {
			t.Fatalf("expected binary data error, got %v", err)
		}
	})
}
