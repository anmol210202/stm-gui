package steam

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func createMinimalELF(t *testing.T, class int) string {
	t.Helper()
	tmp := filepath.Join(t.TempDir(), "test.elf")

	var header []byte
	if class == 32 {
		header = make([]byte, 52)
		copy(header[0:4], []byte{0x7f, 'E', 'L', 'F'})
		header[4] = 1
		header[5] = 1
		header[6] = 1
		header[7] = 0
		binary.LittleEndian.PutUint16(header[16:18], 2)
		binary.LittleEndian.PutUint16(header[18:20], 3)
		binary.LittleEndian.PutUint32(header[20:24], 1)
		binary.LittleEndian.PutUint16(header[40:42], 52)
	} else {
		header = make([]byte, 64)
		copy(header[0:4], []byte{0x7f, 'E', 'L', 'F'})
		header[4] = 2
		header[5] = 1
		header[6] = 1
		header[7] = 0
		binary.LittleEndian.PutUint16(header[16:18], 2)
		binary.LittleEndian.PutUint16(header[18:20], 62)
		binary.LittleEndian.PutUint32(header[20:24], 1)
		binary.LittleEndian.PutUint16(header[52:54], 64)
	}

	if err := os.WriteFile(tmp, header, 0755); err != nil {
		t.Fatalf("failed to write mock ELF: %v", err)
	}
	return tmp
}

func TestDetectElfClass(t *testing.T) {
	elf32 := createMinimalELF(t, 32)
	class32, err := DetectElfClass(elf32)
	if err != nil {
		t.Fatalf("failed to detect 32-bit ELF: %v", err)
	}
	if class32 != 32 {
		t.Errorf("expected ELF class 32, got %d", class32)
	}

	elf64 := createMinimalELF(t, 64)
	class64, err := DetectElfClass(elf64)
	if err != nil {
		t.Fatalf("failed to detect 64-bit ELF: %v", err)
	}
	if class64 != 64 {
		t.Errorf("expected ELF class 64, got %d", class64)
	}

	nonElf := filepath.Join(t.TempDir(), "not_an_elf.txt")
	_ = os.WriteFile(nonElf, []byte("hello world"), 0644)
	if _, err := DetectElfClass(nonElf); err == nil {
		t.Error("expected error for non-ELF file, got nil")
	}
}

func TestFindSteamDir(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	if _, err := FindSteamDir(); err == nil {
		t.Error("expected error when no Steam dir exists, got nil")
	}

	mockSteam := filepath.Join(tempHome, ".local/share/Steam")
	if err := os.MkdirAll(mockSteam, 0755); err != nil {
		t.Fatal(err)
	}

	found, err := FindSteamDir()
	if err != nil {
		t.Fatalf("failed to find Steam dir: %v", err)
	}
	if found != mockSteam {
		t.Errorf("expected %s, got %s", mockSteam, found)
	}
}

func TestFindSteamDirPrefersPopulatedRoot(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	empty := filepath.Join(tempHome, ".local/share/Steam")
	debian := filepath.Join(tempHome, ".steam/debian-installation")
	_ = os.MkdirAll(empty, 0755)
	_ = os.MkdirAll(filepath.Join(debian, "steamapps"), 0755)

	found, err := FindSteamDir()
	if err != nil {
		t.Fatalf("FindSteamDir failed: %v", err)
	}
	if found != debian {
		t.Errorf("expected %s, got %s", debian, found)
	}
}

func TestFindSteamDirUsesEnvOverride(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	custom := filepath.Join(tempHome, "custom-steam")
	_ = os.MkdirAll(custom, 0755)
	t.Setenv("STEAM_DIR", custom)

	found, err := FindSteamDir()
	if err != nil {
		t.Fatalf("FindSteamDir failed: %v", err)
	}
	if found != custom {
		t.Errorf("expected %s, got %s", custom, found)
	}
}

func TestDetectArchFromSteamDir(t *testing.T) {
	tempDir := t.TempDir()
	if arch := detectArchFromSteamDir(tempDir); arch != "" {
		t.Errorf("expected empty arch for empty root, got %s", arch)
	}

	elf32, err := os.ReadFile(createMinimalELF(t, 32))
	if err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Join(tempDir, "ubuntu12_32"), 0755)
	_ = os.WriteFile(filepath.Join(tempDir, "ubuntu12_32/steam"), elf32, 0755)
	if arch := detectArchFromSteamDir(tempDir); arch != "i686" {
		t.Errorf("expected i686 for legacy root, got %s", arch)
	}
}

func TestDetectActiveSteamArchFromHook(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")

	slsDir := filepath.Join(tempHome, ".local/share/SLSsteam")
	if err := os.MkdirAll(slsDir, 0755); err != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(slsDir, "SLSsteam.so")
	elf64, err := os.ReadFile(createMinimalELF(t, 64))
	if err != nil {
		t.Fatal(err)
	}
	elf32, err := os.ReadFile(createMinimalELF(t, 32))
	if err != nil {
		t.Fatal(err)
	}

	if got := DetectActiveSteamArch(); got != "unknown" {
		t.Errorf("expected unknown before hook install, got %s", got)
	}

	if err := os.WriteFile(hook, elf64, 0755); err != nil {
		t.Fatal(err)
	}
	if got := DetectActiveSteamArch(); got != "x86_64" {
		t.Errorf("expected x86_64 for 64-bit hook, got %s", got)
	}

	if err := os.WriteFile(hook, elf32, 0755); err != nil {
		t.Fatal(err)
	}
	if got := DetectActiveSteamArch(); got != "i686" {
		t.Errorf("expected i686 for 32-bit hook, got %s", got)
	}
}

func TestDetectActiveSteamArchFromWrapper(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")

	slsDir := filepath.Join(tempHome, ".local/share/SLSsteam")
	pathDir := filepath.Join(slsDir, "path")
	if err := os.MkdirAll(pathDir, 0755); err != nil {
		t.Fatal(err)
	}
	elf32, err := os.ReadFile(createMinimalELF(t, 32))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(slsDir, "alt-SLSsteam.so"), elf32, 0755); err != nil {
		t.Fatal(err)
	}

	wrapper := `#!/bin/sh
LD_AUDIT="$HOME/.local/share/SLSsteam/alt-SLSsteam.so" /usr/bin/steam "$@"
`
	if err := os.WriteFile(filepath.Join(pathDir, "steam"), []byte(wrapper), 0755); err != nil {
		t.Fatal(err)
	}
	if got := archFromAceSLSWrapper(tempHome); got != "i686" {
		t.Errorf("expected i686 from wrapper hook reference, got %s", got)
	}
	if got := DetectActiveSteamArch(); got != "i686" {
		t.Errorf("expected i686 from official wrapper, got %s", got)
	}
}

func TestDetectSteamArchFallsBackToHook(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")

	slsDir := filepath.Join(tempHome, ".local/share/SLSsteam")
	if err := os.MkdirAll(slsDir, 0755); err != nil {
		t.Fatal(err)
	}
	elf64, err := os.ReadFile(createMinimalELF(t, 64))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(slsDir, "SLSsteam.so"), elf64, 0755); err != nil {
		t.Fatal(err)
	}
	if got := DetectSteamArch(t.TempDir()); got != "x86_64" {
		t.Errorf("expected x86_64 from hook fallback, got %s", got)
	}
}

func TestAceSLSWrapperPathExclusion(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("XDG_DATA_HOME", "")

	for _, path := range []string{
		filepath.Join(tempHome, ".local/share/SLSsteam/path/steam"),
		filepath.Join(tempHome, ".local/share/SLSsteam/path/steam-native/sub"),
		filepath.Join(tempHome, ".local/bin/steam"),
	} {
		if !isAceSLSWrapperPath(tempHome, path) {
			t.Errorf("expected %s to be excluded as an official wrapper path", path)
		}
	}
	for _, path := range []string{
		filepath.Join(tempHome, ".local/bin/steam-extra"),
		filepath.Join(tempHome, ".local/bin-extra/steam"),
		"/usr/bin/steam",
	} {
		if isAceSLSWrapperPath(tempHome, path) {
			t.Errorf("expected %s not to be excluded", path)
		}
	}
}

func TestFindRealSteamBinaryExcludesLauncher(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")

	real, err := FindRealSteamBinary("")
	if err != nil {
		t.Skip("no system Steam binary available")
	}

	launcher := filepath.Join(tempHome, ".local/bin/steam")
	if err := os.MkdirAll(filepath.Dir(launcher), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(launcher, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	found, err := FindRealSteamBinary(launcher)
	if err == nil && found == launcher {
		t.Error("FindRealSteamBinary returned the launcher itself")
	}

	rawLink := filepath.Join(tempHome, "steam-link")
	if err := os.Symlink(real, rawLink); err != nil {
		t.Fatal(err)
	}
	found, err = FindRealSteamBinary(rawLink)
	if err == nil && found == real {
		t.Error("FindRealSteamBinary did not resolve skipSelf before comparing")
	}
}

func TestCleanBlockingSteamCfg(t *testing.T) {
	tmpDir := t.TempDir()

	cfgPath := filepath.Join(tmpDir, "steam.cfg")
	initialContent := "BootStrapperInhibitAll=enable\nBootStrapperForceSelfUpdate=disable\nSomeOtherConfig=value\n"
	_ = os.WriteFile(cfgPath, []byte(initialContent), 0644)

	if !HasBlockingSteamCfg(tmpDir) {
		t.Error("expected HasBlockingSteamCfg to return true")
	}

	cleaned, err := CleanBlockingSteamCfg(tmpDir)
	if err != nil {
		t.Fatalf("CleanBlockingSteamCfg failed: %v", err)
	}
	if !cleaned {
		t.Error("expected CleanBlockingSteamCfg to report true for cleaned file")
	}
	if HasBlockingSteamCfg(tmpDir) {
		t.Error("expected HasBlockingSteamCfg to return false after cleaning")
	}

	data, _ := os.ReadFile(cfgPath)
	if string(data) != "SomeOtherConfig=value\n" {
		t.Errorf("unexpected content after cleaning: %q", string(data))
	}

	_ = os.WriteFile(cfgPath, []byte("BootStrapperInhibitAll=enable\n"), 0644)
	cleaned, err = CleanBlockingSteamCfg(tmpDir)
	if err != nil {
		t.Fatalf("CleanBlockingSteamCfg failed: %v", err)
	}
	if !cleaned {
		t.Error("expected cleaned to be true")
	}
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Error("expected steam.cfg to be deleted when only blocking directives were present")
	}
}

func TestCleanBlockingSteamCfgPreservesBlankLines(t *testing.T) {
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "steam.cfg")
	content := "BootStrapperInhibitAll=enable\n\nSomeOtherConfig=value\n\n"
	if err := os.WriteFile(cfgPath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	cleaned, err := CleanBlockingSteamCfg(tmpDir)
	if err != nil {
		t.Fatalf("CleanBlockingSteamCfg failed: %v", err)
	}
	if !cleaned {
		t.Error("expected cleaned to be true")
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "\nSomeOtherConfig=value\n\n" {
		t.Errorf("blank lines were not preserved: %q", string(data))
	}
}

func TestBlockingSteamCfgMatchesWholeLinePrefix(t *testing.T) {
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "steam.cfg")

	for _, tc := range []struct {
		content string
		want    bool
	}{
		{"SomeKey=BootStrapperInhibitAll=enable\n", false},
		{"  BootStrapperForceSelfUpdate = disable\n", true},
		{"bootstrapperinhibitall=enable\n", true},
	} {
		if err := os.WriteFile(cfgPath, []byte(tc.content), 0644); err != nil {
			t.Fatal(err)
		}
		if got := HasBlockingSteamCfg(tmpDir); got != tc.want {
			t.Errorf("HasBlockingSteamCfg(%q) = %v, want %v", tc.content, got, tc.want)
		}
	}
}

func TestCleanBlockingSteamCfgReportsReadError(t *testing.T) {
	tmpDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(tmpDir, "steam.cfg"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := CleanBlockingSteamCfg(tmpDir); err == nil {
		t.Error("expected CleanBlockingSteamCfg to report an unreadable config")
	}
}

func TestClearAppCachePreservesClientCache(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)

	mockSteam := filepath.Join(tempHome, ".local/share/Steam")
	appcacheDir := filepath.Join(mockSteam, "appcache")
	_ = os.MkdirAll(appcacheDir, 0755)

	appinfo := filepath.Join(appcacheDir, "appinfo.vdf")
	pkginfo := filepath.Join(appcacheDir, "packageinfo.vdf")
	_ = os.WriteFile(appinfo, []byte("data"), 0644)
	_ = os.WriteFile(pkginfo, []byte("data"), 0644)

	ClearAppCache(mockSteam)
	for _, path := range []string{appinfo, pkginfo} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("expected %s to be preserved, got err=%v", path, err)
		}
	}
}

func TestIsSLSsteamInjectedInRunningSteam(t *testing.T) {
	origPIDs := RunningSteamPIDs
	origReadMaps := ReadProcMaps
	defer func() {
		RunningSteamPIDs = origPIDs
		ReadProcMaps = origReadMaps
	}()

	RunningSteamPIDs = func() []int { return nil }
	if IsSLSsteamInjectedInRunningSteam() {
		t.Error("expected false when no steam running")
	}

	RunningSteamPIDs = func() []int { return []int{12345} }
	ReadProcMaps = func(pid int) (string, error) {
		return "7f1234000-7f1235000 r-xp 00000000 08:01 12345 /usr/bin/steam\n", nil
	}
	if IsSLSsteamInjectedInRunningSteam() {
		t.Error("expected false when SLSsteam.so is not in maps")
	}

	ReadProcMaps = func(pid int) (string, error) {
		return "7f1234000-7f1235000 r-xp 00000000 08:01 12345 /home/test/.local/share/SLSsteam/SLSsteam.so\n", nil
	}
	if !IsSLSsteamInjectedInRunningSteam() {
		t.Error("expected true when SLSsteam.so is in maps")
	}
}

func TestIsCloudRedirectInjectedInRunningSteam(t *testing.T) {
	origPIDs := RunningSteamPIDs
	origReadMaps := ReadProcMaps
	defer func() {
		RunningSteamPIDs = origPIDs
		ReadProcMaps = origReadMaps
	}()

	RunningSteamPIDs = func() []int { return []int{12345} }
	ReadProcMaps = func(pid int) (string, error) {
		return "7f1234000-7f1235000 r-xp 00000000 08:01 12345 /usr/bin/steam\n", nil
	}
	if IsCloudRedirectInjectedInRunningSteam() {
		t.Error("expected false when cloud_redirect.so not in maps")
	}

	ReadProcMaps = func(pid int) (string, error) {
		return "7f1234000-7f1235000 r-xp 00000000 08:01 12345 /home/test/.local/share/CloudRedirect/cloud_redirect.so\n", nil
	}
	if !IsCloudRedirectInjectedInRunningSteam() {
		t.Error("expected true when cloud_redirect.so in maps")
	}
}

func TestSteamPathsUseCustomXDGDataHome(t *testing.T) {
	home := t.TempDir()
	dataHome := filepath.Join(home, "xdg-data")
	t.Setenv("HOME", home)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", dataHome)

	slsDir := filepath.Join(dataHome, "SLSsteam")
	if err := os.MkdirAll(filepath.Join(slsDir, "path"), 0755); err != nil {
		t.Fatal(err)
	}
	elf64 := createMinimalELF(t, 64)
	hook, err := os.ReadFile(elf64)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(slsDir, "SLSsteam.so"), hook, 0755); err != nil {
		t.Fatal(err)
	}
	if got := DetectActiveSteamArch(); got != "x86_64" {
		t.Errorf("expected x86_64 from custom XDG hook, got %s", got)
	}

	wrapperPath := filepath.Join(slsDir, "path/steam")
	if !isAceSLSWrapperPath(home, wrapperPath) {
		t.Error("expected custom XDG SLSsteam wrapper to be excluded")
	}
	if err := os.Remove(filepath.Join(slsDir, "SLSsteam.so")); err != nil {
		t.Fatal(err)
	}
	elf32 := createMinimalELF(t, 32)
	altHook, err := os.ReadFile(elf32)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(slsDir, "alt-SLSsteam.so"), altHook, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wrapperPath, []byte("#!/bin/sh\nLD_AUDIT=\"$STM_DATA_HOME/SLSsteam/alt-SLSsteam.so\" exec /usr/bin/steam \"$@\"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if got := archFromAceSLSWrapper(home); got != "i686" {
		t.Errorf("expected i686 from custom XDG wrapper hook reference, got %s", got)
	}

	steamRoot := filepath.Join(dataHome, "Steam")
	if err := os.MkdirAll(filepath.Join(steamRoot, "steamapps"), 0755); err != nil {
		t.Fatal(err)
	}
	found, err := FindSteamDir()
	if err != nil || found != steamRoot {
		t.Errorf("FindSteamDir() = %q, %v; want %q", found, err, steamRoot)
	}
}

func TestCleanEmptyAppManifests(t *testing.T) {
	tempSteam := t.TempDir()
	appsDir := filepath.Join(tempSteam, "steamapps")
	commonDir := filepath.Join(appsDir, "common")
	for _, dir := range []string{"EmptyGame", "NonEmptyGame", "CaseGame", "MountedGame"} {
		if err := os.MkdirAll(filepath.Join(commonDir, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(commonDir, "NonEmptyGame", "game.bin"), []byte("data"), 0644); err != nil {
		t.Fatal(err)
	}

	stalePath := filepath.Join(appsDir, "appmanifest_100.acf")
	depotPath := filepath.Join(appsDir, "appmanifest_200.acf")
	filesPath := filepath.Join(appsDir, "appmanifest_300.acf")
	mismatchPath := filepath.Join(appsDir, "appmanifest_400.acf")
	casePath := filepath.Join(appsDir, "appmanifest_500.acf")
	mountedPath := filepath.Join(appsDir, "appmanifest_600.acf")

	stale := `"AppState"
{
	"appid" "100"
	"installdir" "EmptyGame"
	"StateFlags" "4"
	"SizeOnDisk" "0"
	"InstalledDepots"
	{
	}
}
`
	withDepot := `"AppState"
{
	"appid" "200"
	"installdir" "EmptyGame"
	"StateFlags" "4"
	"SizeOnDisk" "0"
	"InstalledDepots"
	{
		"200"
		{
			"manifest" "1"
		}
	}
}
`
	withFiles := `"AppState"
{
	"appid" "300"
	"installdir" "NonEmptyGame"
	"StateFlags" "4"
	"SizeOnDisk" "0"
	"InstalledDepots"
	{
	}
}
`
	withMismatch := `"AppState"
{
	"appid" "999"
	"installdir" "EmptyGame"
	"StateFlags" "4"
	"SizeOnDisk" "0"
	"InstalledDepots"
	{
	}
}
`
	caseInsensitive := `"AppState"
{
	"APPID" "500"
	"InstallDir" "CaseGame"
	"StateFlags" "4"
	"SizeOnDisk" "0"
	"InstalledDepots"
	{
	}
}
`
	withMountedDepots := `"AppState"
{
	"appid" "600"
	"installdir" "MountedGame"
	"StateFlags" "4"
	"SizeOnDisk" "0"
	"InstalledDepots"
	{
	}
	"MountedDepots"
	{
		"600"
		{
			"manifest" "1"
		}
	}
}
`

	for path, data := range map[string]string{
		stalePath:    stale,
		depotPath:    withDepot,
		filesPath:    withFiles,
		mismatchPath: withMismatch,
		casePath:     caseInsensitive,
		mountedPath:  withMountedDepots,
	} {
		if err := os.WriteFile(path, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}

	if got := CleanEmptyAppManifests(""); got != 0 {
		t.Errorf("expected 0 removals for empty Steam dir, got %d", got)
	}
	if got := CleanEmptyAppManifests(tempSteam); got != 2 {
		t.Fatalf("expected 2 stale manifests removed, got %d", got)
	}
	for _, path := range []string{stalePath, casePath} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("expected stale manifest %s to be removed, got err=%v", path, err)
		}
	}
	for _, path := range []string{depotPath, filesPath, mismatchPath, mountedPath} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("expected %s to be preserved, got err=%v", path, err)
		}
	}
}
