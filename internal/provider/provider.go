// Package provider contains stable identifiers and user-facing metadata for
// the supported metadata providers.
package provider

type ID string

const (
	Hubcap   ID = "hubcap"
	LuaTools ID = "luatools"
	Ryuu     ID = "ryuu"
)

type Descriptor struct {
	ID           ID
	Name         string
	KeyLabel     string
	SetupCommand string
	SetupURL     string
}

var descriptors = map[ID]Descriptor{
	Hubcap: {
		ID:           Hubcap,
		Name:         "Hubcap",
		KeyLabel:     "Hubcap API Key",
		SetupCommand: "stm config set hubcap_key <KEY>",
		SetupURL:     "https://hubcapmanifest.com/api-keys",
	},
	LuaTools: {
		ID:           LuaTools,
		Name:         "lua.tools",
		KeyLabel:     "lua.tools Session",
		SetupCommand: "stm config set luatools_token <TOKEN>",
	},
	Ryuu: {
		ID:           Ryuu,
		Name:         "Ryuu",
		KeyLabel:     "Ryuu Auth Key",
		SetupCommand: "stm config set ryuu_key <KEY>",
		SetupURL:     "https://generator.ryuu.lol",
	},
}

// All returns the descriptors in canonical order.
func All() []Descriptor {
	return []Descriptor{descriptors[Hubcap], descriptors[LuaTools], descriptors[Ryuu]}
}

// DescriptorFor returns the descriptor for a provider ID, defaulting to Hubcap
// for unknown or empty IDs.
func DescriptorFor(id string) Descriptor {
	if descriptor, ok := descriptors[ID(id)]; ok {
		return descriptor
	}
	return descriptors[Hubcap]
}

// Name returns the user-facing provider name.
func Name(id string) string {
	return DescriptorFor(id).Name
}
