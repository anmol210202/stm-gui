package steam

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFamilyAccountIDs(t *testing.T) {
	steamDir := t.TempDir()
	userDir := filepath.Join(steamDir, "userdata", "1092601791", "config")
	if err := os.MkdirAll(userDir, 0755); err != nil {
		t.Fatal(err)
	}
	cfg := `"UserLocalConfigStore"
{
	"FamilyGroup"
	{
		"groupid"		"123"
		"members"
		{
			"0"
			{
				"accountid"		"111"
			}
			"1"
			{
				"accountid"		"222"
			}
		}
	}
}`
	if err := os.WriteFile(filepath.Join(userDir, "localconfig.vdf"), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}
	got := FamilyAccountIDs(steamDir)
	if len(got) != 3 || got[0] != 111 || got[1] != 222 || got[2] != 1092601791 {
		t.Fatalf("unexpected family account IDs: %v", got)
	}
}
