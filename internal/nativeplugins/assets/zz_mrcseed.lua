local MRCSeed = { version = "1.0" }
MRCSEED = MRCSeed

local ffi = require("ffi")
pcall(ffi.cdef, "unsigned long long strtoull(const char*, char**, int);")

local overrides = {}

local function loadOverrides()
  overrides = {}
  local ok, node = pcall(function() return SLS.config:getNode("MRCIds") end)
  if not ok or node == nil or not node.isDefined or not node.isMap then return end

  local okPairs, pairs = pcall(function() return node:asPairList() end)
  if not okPairs or pairs == nil then return end

  for _, pair in ipairs(pairs) do
    local okEntry, manifest, code = pcall(function()
      return pair[1]:asInt(), pair[2]:asString()
    end)
    if okEntry and manifest ~= nil and type(code) == "string" and code:match("^%d+$") then
      overrides[#overrides + 1] = { manifest = tostring(manifest), code = code }
    end
  end
end

local function parseCode(code)
  local ok, value = pcall(function()
    return ffi.C.strtoull(ffi.cast("const char*", code), ffi.cast("char**", 0), 10)
  end)
  if ok then return value end
  return nil
end

local function seed(tag)
  local spaceBunny = rawget(_G, "SpaceBunny") or rawget(_G, "DOWNLOAD_X64")
  if type(spaceBunny) ~= "table" or type(spaceBunny.MRCCache) ~= "table" then return end

  local seeded = 0
  for _, override in ipairs(overrides) do
    local code = parseCode(override.code)
    if code ~= nil then
      spaceBunny.MRCCache[override.manifest] = {
        code = code,
        expires = os.time() + 86400,
        via = "config",
      }
      seeded = seeded + 1
    end
  end
  if seeded > 0 then
    log.info("[MRCSeed] " .. tag .. " seeded " .. seeded .. " MRC override(s)")
  end
end

loadOverrides()
seed("load")

if SLS.registerCallback then
  SLS.registerCallback("SLSsteam::configLoaded", function() loadOverrides(); seed("configLoaded") end)
  SLS.registerCallback("SLSsteam::luaReload", function() loadOverrides(); seed("luaReload") end)
  SLS.registerCallback("SLSsteam::initialized", function() seed("initialized") end)
end
