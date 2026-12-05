package main

import (
	"fmt"
	"os"
	"strings"

	"stm/internal/config"
	"stm/internal/metadata"
	"stm/internal/ui"
)

func canonicalConfigKey(key string) string {
	switch key {
	case "hubcap_key":
		return "hubcap_key"
	case "ryuu_key":
		return "ryuu_key"
	case "steam_api_key":
		return "steam_api_key"
	case "luatools_token":
		return "luatools_token"
	case "metadata_priority":
		return "metadata_priority"
	case "hubcap_budget_mode":
		return "hubcap_budget_mode"
	default:
		return key
	}
}

func runConfigCommand(args []string) {
	if len(args) == 0 || args[0] == "get" || args[0] == "list" || args[0] == "show" {
		ui.Header("STM Configuration & Integration Keys")
		ui.Row("Hubcap API Key", maskSecret(config.GetHubcapKey()))
		ui.Row("Ryuu Auth Key", maskSecret(config.GetRyuuKey()))
		luatoolsToken, _, _ := config.GetLuaToolsSession()
		if luatoolsToken == "" && metadata.LuaToolsSessionAvailable() {
			luatoolsToken = "available via Lumen session"
		}
		ui.Row("lua.tools Session", maskSecret(luatoolsToken))
		ui.Row("Metadata Priority", config.GetMetadataPriority())
		ui.Row("Hubcap Budget Mode", config.GetHubcapBudgetMode())
		providers := make([]string, 0, 3)
		if config.GetHubcapKey() != "" {
			providers = append(providers, "Hubcap")
		}
		if metadata.LuaToolsSessionAvailable() {
			providers = append(providers, "lua.tools")
		}
		if config.GetRyuuKey() != "" {
			providers = append(providers, "Ryuu")
		}
		if len(providers) == 0 {
			ui.Row("Metadata Providers", fmt.Sprintf("%snone configured%s", ui.Yellow, ui.Reset))
		} else {
			ui.Row("Metadata Providers", strings.Join(providers, " + "))
		}
		if state, err := config.LoadState(); err == nil && state.LastMetadataFallback != "" {
			ui.Row("Last Fallback", state.LastMetadataFallback)
		}

		if ks, err := metadata.LoadKeyStore(); err == nil {
			ui.Row("Cached Depot Keys", fmt.Sprintf("%d keys in local keystore", len(ks.DepotKeys)))
		}

		ui.Footer()
		fmt.Printf("  %sTo configure keys:%s\n", ui.Bold, ui.Reset)
		fmt.Printf("    stm config set hubcap_key <KEY>         %s# Set Hubcap manifest API key%s\n", ui.Subtext, ui.Reset)
		fmt.Printf("    stm config set ryuu_key <KEY>           %s# Set Ryuu Manifests auth key%s\n", ui.Subtext, ui.Reset)
		fmt.Printf("    stm game achievements set-key <KEY>                %s# Optional offline achievement pre-seed%s\n", ui.Subtext, ui.Reset)
		fmt.Printf("    stm config set luatools_token <TOKEN>   %s# Set lua.tools access token%s\n", ui.Subtext, ui.Reset)
		fmt.Printf("    stm config set metadata_priority <p>    %s# Prefer hubcap, luatools, or ryuu first%s\n", ui.Subtext, ui.Reset)
		fmt.Printf("    stm config set hubcap_budget_mode <m>   %s# local, hybrid, or server%s\n\n", ui.Subtext, ui.Reset)
		return
	}

	subcmd := strings.ToLower(args[0])
	switch subcmd {
	case "set":
		if len(args) < 3 {
			ui.Fail("Usage: stm config set <key_name> <value>")
			ui.Info("Supported keys: hubcap_key, ryuu_key, steam_api_key, luatools_token, metadata_priority, hubcap_budget_mode")
			os.Exit(1)
		}
		keyName := canonicalConfigKey(strings.ToLower(args[1]))
		val := strings.TrimSpace(args[2])

		switch keyName {
		case "hubcap_key":
			if err := config.SetHubcapKey(val); err != nil {
				ui.Fail(fmt.Sprintf("Failed to set Hubcap key: %v", err))
				os.Exit(1)
			}
			ui.Pass("✓ Hubcap API Key saved successfully.")
		case "ryuu_key":
			if err := config.SetRyuuKey(val); err != nil {
				ui.Fail(fmt.Sprintf("Failed to set Ryuu auth key: %v", err))
				os.Exit(1)
			}
			ui.Pass("✓ Ryuu Auth Key saved successfully.")
		case "steam_api_key":
			if err := config.SetSteamAPIKey(val); err != nil {
				ui.Fail(fmt.Sprintf("Failed to set Steam API key: %v", err))
				os.Exit(1)
			}
			ui.Pass("✓ Steam Web API Key saved successfully.")
		case "luatools_token":
			if err := config.SetLuaToolsSession(val, "", 0); err != nil {
				ui.Fail(fmt.Sprintf("Failed to set lua.tools token: %v", err))
				os.Exit(1)
			}
			ui.Pass("✓ lua.tools Access Token saved successfully.")
		case "metadata_priority":
			if err := config.SetMetadataPriority(val); err != nil {
				ui.Fail(err.Error())
				os.Exit(1)
			}
			ui.Pass(fmt.Sprintf("✓ Metadata priority set to %s.", config.GetMetadataPriority()))
		case "hubcap_budget_mode":
			if err := config.SetHubcapBudgetMode(val); err != nil {
				ui.Fail(err.Error())
				os.Exit(1)
			}
			ui.Pass(fmt.Sprintf("✓ Hubcap budget mode set to %s.", config.GetHubcapBudgetMode()))
		default:
			ui.Fail(fmt.Sprintf("Unknown configuration key: %s", keyName))
			ui.Info("Supported keys: hubcap_key, ryuu_key, steam_api_key, luatools_token, metadata_priority, hubcap_budget_mode")
			os.Exit(1)
		}

	case "unset", "del", "remove", "rm":
		if len(args) < 2 {
			ui.Fail("Usage: stm config unset <key_name>")
			os.Exit(1)
		}
		keyName := canonicalConfigKey(strings.ToLower(args[1]))
		switch keyName {
		case "hubcap_key":
			if err := config.SetHubcapKey(""); err != nil {
				ui.Fail(fmt.Sprintf("Failed to remove Hubcap key: %v", err))
				os.Exit(1)
			}
			ui.Pass("✓ Hubcap API Key removed.")
		case "ryuu_key":
			if err := config.SetRyuuKey(""); err != nil {
				ui.Fail(fmt.Sprintf("Failed to remove Ryuu auth key: %v", err))
				os.Exit(1)
			}
			ui.Pass("✓ Ryuu Auth Key removed.")
		case "steam_api_key":
			if err := config.SetSteamAPIKey(""); err != nil {
				ui.Fail(fmt.Sprintf("Failed to remove Steam API key: %v", err))
				os.Exit(1)
			}
			ui.Pass("✓ Steam Web API Key removed.")
		case "luatools_token":
			if err := config.SetLuaToolsSession("", "", 0); err != nil {
				ui.Fail(fmt.Sprintf("Failed to remove lua.tools token: %v", err))
				os.Exit(1)
			}
			ui.Pass("✓ lua.tools Access Token removed.")
		case "metadata_priority":
			if err := config.SetMetadataPriority(""); err != nil {
				ui.Fail(err.Error())
				os.Exit(1)
			}
			ui.Pass("✓ Metadata priority reset to hubcap.")
		case "hubcap_budget_mode":
			if err := config.SetHubcapBudgetMode(""); err != nil {
				ui.Fail(err.Error())
				os.Exit(1)
			}
			ui.Pass("✓ Hubcap budget mode reset to hybrid.")
		default:
			ui.Fail(fmt.Sprintf("Unknown configuration key: %s", keyName))
			os.Exit(1)
		}

	default:
		ui.Fail(fmt.Sprintf("Unknown config subcommand: %s. Use 'stm config get' or 'stm config set <key> <val>'.", subcmd))
		os.Exit(1)
	}
}
