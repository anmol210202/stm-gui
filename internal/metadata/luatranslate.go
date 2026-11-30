package metadata

import "stm/internal/luafile"

// TranslateLuaFile converts a statically parsed Lua file into native depot
// metadata. Manifest pins are included only when locking is requested.
func TranslateLuaFile(file *luafile.File, lock bool) *LuaToolsManifest {
	if file == nil {
		return nil
	}
	result := &LuaToolsManifest{
		AppID:         file.AppID,
		DepotKeys:     file.DepotKeys(),
		ManifestIDs:   make(map[int]string),
		AppTokens:     file.AppTokens(),
		ExtraAppIDs:   file.ExtraAppIDs(),
		ExtraAppNames: file.AppNames(),
	}
	result.AppKey = result.DepotKeys[file.AppID]
	if lock {
		result.ManifestIDs = file.ActivePins()
	}
	return result
}
