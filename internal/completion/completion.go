package completion

import (
	"fmt"
	"strings"
)

var AllCommands = []string{
	"tui",
	"search",
	"add",
	"plan",
	"post",
	"remove",
	"list",
	"verify",
	"jobs",
	"config",
	"cloud",
	"status",
	"launch",
	"snapshot",
	"rollback",
	"report",
	"logs",
	"completion",
	"credits",
	"version",
	"doctor",
	"fix",
	"cheevo",
	"drm",
	"launch-hook",
	"purge",
	"install",
	"update",
	"help",
}

var commandAliases = []string{
	"gui", "app", "rm", "ls", "cfg", "doc", "check", "check-app", "repair",
	"achievements", "achievement", "steamless", "troubleshoot", "support",
	"log", "autocomplete", "credit", "authors", "thanks", "on-launch",
	"uninstall", "backup", "restore", "upgrade",
}

func allCommandWords() string {
	return strings.Join(append(append([]string{}, AllCommands...), commandAliases...), " ")
}

// GenBashCompletion generates a bash completion script for stm
func GenBashCompletion() string {
	return fmt.Sprintf(`#!/usr/bin/env bash
# Bash completion script for stm (Steam Tool Manager)
# Install:
#   eval "$(stm completion bash)"
#   or save to ~/.local/share/bash-completion/completions/stm

_stm_completions() {
    local cur prev words cword
    _init_completion 2>/dev/null || {
        cur="${COMP_WORDS[COMP_CWORD]}"
        prev="${COMP_WORDS[COMP_CWORD-1]}"
    }

    local commands="%s"

    if [ "$COMP_CWORD" -eq 1 ]; then
        COMPREPLY=($(compgen -W "$commands" -- "$cur"))
        return 0
    fi

    case "${COMP_WORDS[1]}" in
        config|cfg)
            COMPREPLY=($(compgen -W "get set unset list show hubcap_key steam_api_key luatools_token" -- "$cur"))
            return 0
            ;;
        cloud)
            COMPREPLY=($(compgen -W "status list sync help --all --account" -- "$cur"))
            return 0
            ;;
        completion|autocomplete)
            COMPREPLY=($(compgen -W "bash zsh fish" -- "$cur"))
            return 0
            ;;
        report|troubleshoot|support)
            COMPREPLY=($(compgen -W "--copy -c --output -o" -- "$cur"))
            return 0
            ;;
        install)
            COMPREPLY=($(compgen -W "--64" -- "$cur"))
            return 0
            ;;
        launch)
            COMPREPLY=($(compgen -W "--foreground -f --fg" -- "$cur"))
            return 0
            ;;
        add)
            COMPREPLY=($(compgen -W "--install -i" -- "$cur"))
            return 0
            ;;
        cheevo|achievements|achievement)
            if [ "$COMP_CWORD" -eq 2 ]; then
                COMPREPLY=($(compgen -W "set-key key" -- "$cur"))
                return 0
            fi
            COMPREPLY=($(compgen -W "--key --api-key --lang --force -f" -- "$cur"))
            return 0
            ;;
        drm|steamless)
            if [ "$COMP_CWORD" -eq 2 ]; then
                COMPREPLY=($(compgen -W "check unpack restore help" -- "$cur"))
                return 0
            fi
            ;;
    esac

    COMPREPLY=()
    return 0
}

complete -F _stm_completions stm
`, allCommandWords())
}

// GenZshCompletion generates a zsh completion script for stm
func GenZshCompletion() string {
	return `#compdef stm
# Zsh completion script for stm (Steam Tool Manager)
# Install:
#   stm completion zsh > ~/.zfunc/_stm
#   (ensure fpath=(~/.zfunc $fpath) and autoload -Uz compinit && compinit are in ~/.zshrc)

_stm() {
    local curcontext="$curcontext" state line
    typeset -A opt_args

    _arguments -C \
        '1: :->command' \
        '*:: :->args'

    case $state in
        command)
            local -a commands
            commands=(
                'tui:Interactive terminal companion'
                'search:Search Steam Store for games and DLCs'
                'add:Unlock a game in the Steam library'
                'plan:Preview depots, DLCs, saves and achievements for an app'
                'post:Run optional post-install tasks (DRM, shortcuts)'
                'remove:Remove an unlocked game'
                'list:List unlocked games'
                'verify:Verify install, saves and achievements for an app'
                'jobs:Show install/download state for tracked apps'
                'config:View or set API keys and configuration'
                'cloud:Inspect and sync CloudRedirect saves'
                'status:Show install, snapshot and launcher state'
                'launch:Launch Steam via the managed wrapper'
                'snapshot:Create a safety snapshot'
                'rollback:Restore the previous snapshot'
                'report:Generate a diagnostic support bundle'
                'logs:Print sanitized hook log tail'
                'completion:Generate shell completion script'
                'credits:Show upstream authors and community testers'
                'version:Show CLI and manifest version'
                'doctor:Check hooks, API pipe and ELF architecture'
                'fix:Auto-repair permissions, config and API pipe'
                'cheevo:Generate achievement schemas (SLS-AH)'
                'drm:Detect and unpack SteamStub DRM'
                'launch-hook:Run the post-game launch hook'
                'purge:Remove hooks and restore stock Steam'
                'install:Deploy AceSLS/SLSsteam and CloudRedirect'
                'update:Check for and install stm updates'
                'help:Show help screen'
            )
            _describe -t commands 'stm commands' commands
            ;;
        args)
            case $line[1] in
                config|cfg)
                    _values 'config action' 'get[Show configuration]' 'set[Set a key]' 'unset[Remove a key]' 'list[Show configuration]' 'show[Show configuration]'
                    _values 'config key' 'hubcap_key[Hubcap API key]' 'steam_api_key[Steam Web API key]' 'luatools_token[lua.tools access token]'
                    ;;
                cloud)
                    _values 'cloud action' 'status[Provider and auth status]' 'list[List cloud save entries]' 'sync[Sync cloud saves]' 'help[Show cloud usage]'
                    _arguments '--all[Sync all cloud saves]' '--account[Override CloudRedirect account ID]:account:'
                    ;;
                completion|autocomplete)
                    _values 'shell' 'bash[Bash completion script]' 'zsh[Zsh completion script]' 'fish[Fish completion script]'
                    ;;
                report|troubleshoot|support)
                    _arguments \
                        '--copy[Copy diagnostic report to clipboard]' \
                        '-c[Copy diagnostic report to clipboard]' \
                        '--output[Write report to custom output file]:filename:_files' \
                        '-o[Write report to custom output file]:filename:_files'
                    ;;
                install)
                    _arguments \
                        '--64[Force 64-bit installation]'
                    ;;
                launch)
                    _arguments \
                        '--foreground[Attach live terminal logs]' \
                        '-f[Attach live terminal logs]' \
                        '--fg[Attach live terminal logs]'
                    ;;
                add)
                    _arguments \
                        '--install[Queue native download]' \
                        '-i[Queue native download]'
                    ;;
                cheevo|achievements|achievement)
                    if (( CURRENT == 1 )); then
                        _values 'cheevo action' 'set-key[Save Steam Web API key]' 'key[Save Steam Web API key]'
                    else
                        _arguments \
                            '--key[Steam Web API key]:key:' \
                            '--api-key[Steam Web API key]:key:' \
                            '--lang[Schema language]:language:' \
                            '--force[Overwrite existing schemas]' \
                            '-f[Overwrite existing schemas]'
                    fi
                    ;;
                drm|steamless)
                    if (( CURRENT == 1 )); then
                        _values 'drm action' 'check[Report packed executables]' 'unpack[Back up and unpack in place]' 'restore[Restore original executables]' 'help[Show DRM usage]'
                    fi
                    ;;
            esac
            ;;
    esac
}

_stm "$@"
`
}

// GenFishCompletion generates a fish completion script for stm
func GenFishCompletion() string {
	return `# Fish completion script for stm (Steam Tool Manager)
# Install:
#   stm completion fish > ~/.config/fish/completions/stm.fish

complete -c stm -f

# Top level commands
complete -c stm -n "__fish_use_subcommand" -a tui -d "Interactive terminal companion"
complete -c stm -n "__fish_use_subcommand" -a search -d "Search Steam Store for games and DLCs"
complete -c stm -n "__fish_use_subcommand" -a add -d "Unlock a game in the Steam library"
complete -c stm -n "__fish_use_subcommand" -a plan -d "Preview depots, DLCs, saves and achievements"
complete -c stm -n "__fish_use_subcommand" -a post -d "Run optional post-install tasks"
complete -c stm -n "__fish_use_subcommand" -a remove -d "Remove an unlocked game"
complete -c stm -n "__fish_use_subcommand" -a list -d "List unlocked games"
complete -c stm -n "__fish_use_subcommand" -a verify -d "Verify install, saves and achievements"
complete -c stm -n "__fish_use_subcommand" -a jobs -d "Show native install jobs"
complete -c stm -n "__fish_use_subcommand" -a config -d "View or set API keys"
complete -c stm -n "__fish_use_subcommand" -a cloud -d "Inspect and sync CloudRedirect saves"
complete -c stm -n "__fish_use_subcommand" -a status -d "Show install and launcher state"
complete -c stm -n "__fish_use_subcommand" -a launch -d "Launch Steam via managed wrapper"
complete -c stm -n "__fish_use_subcommand" -a snapshot -d "Create a safety snapshot"
complete -c stm -n "__fish_use_subcommand" -a rollback -d "Restore previous snapshot"
complete -c stm -n "__fish_use_subcommand" -a report -d "Generate diagnostic support bundle"
complete -c stm -n "__fish_use_subcommand" -a logs -d "Print sanitized hook log tail"
complete -c stm -n "__fish_use_subcommand" -a completion -d "Generate shell completion script"
complete -c stm -n "__fish_use_subcommand" -a credits -d "Show upstream authors and testers"
complete -c stm -n "__fish_use_subcommand" -a version -d "Show CLI and manifest version"
complete -c stm -n "__fish_use_subcommand" -a doctor -d "Check hooks, API pipe and ELF architecture"
complete -c stm -n "__fish_use_subcommand" -a fix -d "Auto-repair permissions, config and pipe"
complete -c stm -n "__fish_use_subcommand" -a cheevo -d "Generate achievement schemas (SLS-AH)"
complete -c stm -n "__fish_use_subcommand" -a drm -d "Detect and unpack SteamStub DRM"
complete -c stm -n "__fish_use_subcommand" -a launch-hook -d "Run the post-game launch hook"
complete -c stm -n "__fish_use_subcommand" -a purge -d "Remove hooks and restore stock Steam"
complete -c stm -n "__fish_use_subcommand" -a install -d "Deploy AceSLS/SLSsteam and CloudRedirect"
complete -c stm -n "__fish_use_subcommand" -a update -d "Check for and install stm updates"
complete -c stm -n "__fish_use_subcommand" -a help -d "Show help"
complete -c stm -n "__fish_use_subcommand" -a "gui app rm ls cfg doc check repair achievements achievement steamless troubleshoot support log autocomplete credit authors thanks on-launch uninstall backup restore upgrade"

# Subcommands and flags
complete -c stm -n "__fish_seen_subcommand_from config cfg" -a "get set unset list show hubcap_key steam_api_key luatools_token"
complete -c stm -n "__fish_seen_subcommand_from cloud" -a "status list sync help"
complete -c stm -n "__fish_seen_subcommand_from cloud" -l all -d "Sync all cloud saves"
complete -c stm -n "__fish_seen_subcommand_from cloud" -l account -r -d "Override CloudRedirect account ID"
complete -c stm -n "__fish_seen_subcommand_from completion autocomplete" -a "bash zsh fish"
complete -c stm -n "__fish_seen_subcommand_from report troubleshoot support" -l copy -s c -d "Copy report to clipboard"
complete -c stm -n "__fish_seen_subcommand_from report troubleshoot support" -l output -s o -r -d "Specify output filename"
complete -c stm -n "__fish_seen_subcommand_from install" -l 64 -d "Force 64-bit installation"
complete -c stm -n "__fish_seen_subcommand_from launch" -l foreground -s f -d "Attach live terminal logs"
complete -c stm -n "__fish_seen_subcommand_from launch" -l fg -d "Attach live terminal logs"
complete -c stm -n "__fish_seen_subcommand_from add" -l install -s i -d "Queue native download"
complete -c stm -n "__fish_seen_subcommand_from cheevo achievements achievement" -a "set-key key"
complete -c stm -n "__fish_seen_subcommand_from cheevo achievements achievement" -l key -r -d "Steam Web API key"
complete -c stm -n "__fish_seen_subcommand_from cheevo achievements achievement" -l api-key -r -d "Steam Web API key"
complete -c stm -n "__fish_seen_subcommand_from cheevo achievements achievement" -l lang -r -d "Schema language"
complete -c stm -n "__fish_seen_subcommand_from cheevo achievements achievement" -l force -s f -d "Overwrite existing schemas"
complete -c stm -n "__fish_seen_subcommand_from drm steamless" -a "check unpack restore help"
`
}
