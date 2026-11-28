package steam

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseVDFSimple(t *testing.T) {
	vdfContent := `
// Top-level comment
"UserLocalConfigStore"
{
	"Software"
	{
		"Valve"
		{
			"Steam"
			{
				"apps"
				{
					"440"
					{
						"LaunchOptions"		"-novid -fullscreen"
						"last_sync_state"	"synchronized"
					}
					"730"
					{
						"name"				"Counter-Strike 2 {Special Edition} // best"
					}
				}
			}
		}
	}
}
`
	doc, err := ParseVDF(vdfContent)
	if err != nil {
		t.Fatalf("ParseVDF failed: %v", err)
	}

	opts, exists := doc.GetAppLaunchOptions(440)
	if !exists || opts != "-novid -fullscreen" {
		t.Errorf("expected -novid -fullscreen, got %q (exists=%v)", opts, exists)
	}

	appsSec := doc.FindAppsSection()
	if appsSec == nil {
		t.Fatalf("expected apps section, got nil")
	}

	app730 := appsSec.FindChild("730")
	if app730 == nil {
		t.Fatalf("expected app 730 section, got nil")
	}

	// Verify that {Special Edition} and // inside quoted string was preserved and not treated as braces or comments
	nameVal := app730.Get("name")
	expectedName := "Counter-Strike 2 {Special Edition} // best"
	if nameVal != expectedName {
		t.Errorf("expected %q, got %q", expectedName, nameVal)
	}
}

func TestSetAndClearAppLaunchOptions(t *testing.T) {
	vdfContent := `"UserLocalConfigStore"
{
	"Software"
	{
		"Valve"
		{
			"Steam"
			{
				"apps"
				{
					"440"
					{
						"LaunchOptions"		"-novid"
					}
				}
			}
		}
	}
}
`
	doc, err := ParseVDF(vdfContent)
	if err != nil {
		t.Fatalf("ParseVDF failed: %v", err)
	}

	// 1. Update existing app 440
	changed := doc.SetAppLaunchOptions(440, `WINEDLLOVERRIDES="version=n,b" %command%`)
	if !changed {
		t.Errorf("expected changed=true when updating 440")
	}
	opts, exists := doc.GetAppLaunchOptions(440)
	if !exists || opts != `WINEDLLOVERRIDES="version=n,b" %command%` {
		t.Errorf("unexpected opts: %s (exists=%v)", opts, exists)
	}

	// 2. Insert new app 4115450 (Phantom Blade Zero)
	pbzOpts := `WINEDLLOVERRIDES="voices38=n,b" bash -c 'gv_t="$1"; shift; cd "$(dirname "$gv_t")" 2>/dev/null || true; a=("$@"); for i in "${!a[@]}"; do case "${a[$i]}" in *.[Ee][Xx][Ee]) a[$i]="$gv_t"; break;; esac; done; exec "${a[@]}"' -- "/games/PBZ/platform/steam/PBZ.exe" %command%`
	changed = doc.SetAppLaunchOptions(4115450, pbzOpts)
	if !changed {
		t.Errorf("expected changed=true when inserting 4115450")
	}
	opts, exists = doc.GetAppLaunchOptions(4115450)
	if !exists || opts != pbzOpts {
		t.Errorf("unexpected pbz opts: %s", opts)
	}

	// 3. Round-trip serialize and re-parse
	serialized := doc.Serialize()
	doc2, err := ParseVDF(serialized)
	if err != nil {
		t.Fatalf("re-parsing serialized VDF failed: %v", err)
	}
	opts2, exists2 := doc2.GetAppLaunchOptions(4115450)
	if !exists2 || opts2 != pbzOpts {
		t.Errorf("round-trip failed to preserve complex pbz opts: %s", opts2)
	}

	// 4. Clear app 440 options
	changed = doc2.SetAppLaunchOptions(440, "")
	if !changed {
		t.Errorf("expected changed=true when clearing 440")
	}
	_, exists = doc2.GetAppLaunchOptions(440)
	if exists {
		t.Errorf("expected app 440 LaunchOptions to be deleted")
	}
}

func TestVDFSaveWithBackup(t *testing.T) {
	tempDir := t.TempDir()
	cfgPath := filepath.Join(tempDir, "localconfig.vdf")

	initial := `"UserLocalConfigStore"
{
	"Software"
	{
		"Valve"
		{
			"Steam"
			{
				"apps"
				{
					"100"
					{
						"LaunchOptions"		"initial"
					}
				}
			}
		}
	}
}
`
	if err := os.WriteFile(cfgPath, []byte(initial), 0644); err != nil {
		t.Fatal(err)
	}

	doc, err := ParseVDF(initial)
	if err != nil {
		t.Fatal(err)
	}

	doc.SetAppLaunchOptions(100, "updated")
	if err := doc.SaveWithBackup(cfgPath); err != nil {
		t.Fatalf("SaveWithBackup failed: %v", err)
	}

	// Verify primary file updated
	curData, err := os.ReadFile(cfgPath)
	if err != nil || !strings.Contains(string(curData), "updated") {
		t.Errorf("expected primary file to have updated: %s", string(curData))
	}

	// Verify .stm.bak exists with initial content
	bakData, err := os.ReadFile(cfgPath + ".stm.bak")
	if err != nil || !strings.Contains(string(bakData), "initial") {
		t.Errorf("expected backup file to have initial content: %s", string(bakData))
	}
}
