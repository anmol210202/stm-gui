package completion

import (
	"fmt"
	"strings"
)

var AllCommands = []string{
	"tui",
	"game",
	"metadata",
	"system",
	"cloud",
	"config",
	"report",
	"logs",
	"completion",
	"version",
	"help",
}

func allCommandWords() string {
	return strings.Join(AllCommands, " ")
}

// GenBashCompletion generates a bash completion script for stm
func GenBashCompletion() string {
	return fmt.Sprintf(`#!/usr/bin/env bash
# Bash completion script for stm (Steam Tool Manager)
# Install:
#   eval "$(stm completion bash)"
#   or save to "${XDG_DATA_HOME:-$HOME/.local/share}/bash-completion/completions/stm"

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
        game)
            COMPREPLY=($(compgen -W "search add plan post verify remove list repair achievements help" -- "$cur"))
            return 0
            ;;
        metadata)
            COMPREPLY=($(compgen -W "status contents audit explain updates manifest request request-update request-branch help" -- "$cur"))
            return 0
            ;;
        system)
            COMPREPLY=($(compgen -W "install update doctor fix status snapshot rollback launch purge help" -- "$cur"))
            return 0
            ;;
        config|cfg)
            COMPREPLY=($(compgen -W "get set unset list show hubcap_key ryuu_key steam_api_key luatools_token metadata_priority hubcap_budget_mode" -- "$cur"))
            return 0
            ;;
        cloud)
            COMPREPLY=($(compgen -W "status list auth logout exclude exclude-owned prune sync publish stats ready help --all --account --token --dry-run --force" -- "$cur"))
            return 0
            ;;
        completion)
            COMPREPLY=($(compgen -W "bash zsh fish" -- "$cur"))
            return 0
            ;;
        report)
            COMPREPLY=($(compgen -W "--copy -c --output -o --logs" -- "$cur"))
            return 0
            ;;
        doctor)
            COMPREPLY=($(compgen -W "--status --fix" -- "$cur"))
            return 0
            ;;
        version)
            COMPREPLY=($(compgen -W "--credits" -- "$cur"))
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
            COMPREPLY=($(compgen -W "--install -i --post --lock --no-lock --appid --name --provider --library-only --allow-incomplete --strict" -- "$cur"))
            return 0
            ;;
        cheevo)
            if [ "$COMP_CWORD" -eq 2 ]; then
                COMPREPLY=($(compgen -W "set-key key" -- "$cur"))
                return 0
            fi
            COMPREPLY=($(compgen -W "--key --api-key --lang --force -f" -- "$cur"))
            return 0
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
                'game:Search, add, plan, verify, remove, or list games'
                'metadata:Provider quotas, Hubcap coverage/updates, Ryuu requests'
                'system:Install, update, repair, snapshot, rollback, or launch Steam'
                'cloud:Manage CloudRedirect saves'
                'config:View or set API keys and configuration'
                'report:Generate a support bundle or print logs'
                'logs:Print sanitized log output'
                'completion:Generate shell completion script'
                'version:Show CLI and manifest version'
                'help:Show help screen'
            )
            _describe -t commands 'stm commands' commands
            ;;
        args)
            case $line[1] in
                config)
                    _values 'config action' 'get[Show configuration]' 'set[Set a key]' 'unset[Remove a key]' 'list[Show configuration]' 'show[Show configuration]'
                    _values 'config key' 'hubcap_key[Hubcap API key]' 'ryuu_key[Ryuu auth key]' 'steam_api_key[Steam Web API key]' 'luatools_token[lua.tools access token]' 'metadata_priority[Preferred metadata provider]' 'hubcap_budget_mode[Hubcap budget mode]'
                    ;;
                cloud)
                    _values 'cloud action' 'status[Provider and auth status]' 'list[List cloud save entries]' 'auth[Browser sign-in for gdrive or onedrive]' 'logout[Remove local cloud credentials]' 'exclude[Keep an owned or family-shared game on normal Steam Cloud]' 'exclude-owned[Remove all owned and family-shared AppIDs]' 'prune[Delete stale unmanaged remote app folders]' 'sync[Sync cloud saves]' 'publish[Push local saves to the remote provider]' 'stats[Toggle achievement and playtime sync]' 'ready[Print offline hook mode]' 'help[Show cloud usage]'
                    _arguments '--all[Sync all managed cloud saves]' '--account[Override CloudRedirect account ID]:account:' '--dry-run[Preview prune without deleting]' '--force[Allow unmanaged or non-managed operations]'
                    ;;
                completion)
                    _values 'shell' 'bash[Bash completion script]' 'zsh[Zsh completion script]' 'fish[Fish completion script]'
                    ;;
                report)
                    _arguments \
                        '--copy[Copy diagnostic report to clipboard]' \
                        '-c[Copy diagnostic report to clipboard]' \
                        '--output[Write report to custom output file]:filename:_files' \
                        '-o[Write report to custom output file]:filename:_files' \
                        '--logs[Print sanitized log tail]:lines:'
                    ;;
                game)
                    _values 'game action' 'search[Search Steam Store]' 'add[Add a game]' 'plan[Preview depots and DLCs]' 'post[Refresh shortcuts]' 'verify[Verify install and saves]' 'remove[Remove a game]' 'list[List games]' 'repair[Repair one app]' 'achievements[Generate schemas]'
                    ;;
                metadata)
                    _values 'metadata action' 'status[Provider health and quotas]' 'contents[Hubcap contents]' 'audit[Compare Hubcap snapshots]' 'explain[Explain depot coverage]' 'updates[List Hubcap updates]' 'manifest[Repair one manifest]' 'request[Request a game]' 'request-update[Request an update]' 'request-branch[Request a branch]'
                    ;;
                system)
                    _values 'system action' 'install[Deploy components]' 'update[Update stm]' 'doctor[Run diagnostics]' 'fix[Repair the system]' 'status[Show status]' 'snapshot[Create snapshot]' 'rollback[Restore snapshot]' 'launch[Launch Steam]' 'purge[Uninstall]'
                    ;;
                doctor)
                    _arguments \
                        '--status[Show install and snapshot state]' \
                        '--fix[Repair system drift or one app]'
                    ;;
                version)
                    _arguments \
                        '--credits[Show upstream authors and community credits]'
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
                        '-i[Queue native download]' \
                        '--post[Run post-install tasks]' \
                        '--lock[Honor imported setManifestid pins]' \
                        '--no-lock[Ignore imported setManifestid pins]' \
                        '--provider[Preferred metadata provider]:provider:(hubcap luatools ryuu)' \
                        '--library-only[Unlock in Steam without staging a download]' \
                        '--allow-incomplete[Continue despite blocking setup issues]' \
                        '--strict[Fail on setup warnings or blockers]' \
                        '--appid[Override imported AppID]:appid:' \
                        '--name[Override game name]:name:'
                    ;;
                cheevo)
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
#   stm completion fish > "${XDG_CONFIG_HOME:-$HOME/.config}/fish/completions/stm.fish"

complete -c stm -f

# Top level commands
complete -c stm -n "__fish_use_subcommand" -a tui -d "Interactive terminal companion"
complete -c stm -n "__fish_use_subcommand" -a game -d "Search, add, plan, verify, remove, or list games"
complete -c stm -n "__fish_use_subcommand" -a metadata -d "Provider quotas and Hubcap coverage"
complete -c stm -n "__fish_use_subcommand" -a system -d "Install, update, repair, snapshot, rollback, or launch"
complete -c stm -n "__fish_use_subcommand" -a cloud -d "Manage CloudRedirect saves"
complete -c stm -n "__fish_use_subcommand" -a config -d "View or set API keys"
complete -c stm -n "__fish_use_subcommand" -a report -d "Generate a support bundle or print logs"
complete -c stm -n "__fish_use_subcommand" -a logs -d "Print sanitized log output"
complete -c stm -n "__fish_use_subcommand" -a completion -d "Generate shell completion script"
complete -c stm -n "__fish_use_subcommand" -a version -d "Show CLI and manifest version"
complete -c stm -n "__fish_use_subcommand" -a help -d "Show help"

# Subcommands and flags
complete -c stm -n "__fish_seen_subcommand_from config" -a "get set unset list show hubcap_key ryuu_key steam_api_key luatools_token metadata_priority hubcap_budget_mode"
complete -c stm -n "__fish_seen_subcommand_from cloud" -a "status list auth logout exclude exclude-owned prune sync publish stats ready help"
complete -c stm -n "__fish_seen_subcommand_from game" -a "search add plan post verify remove list repair achievements help"
complete -c stm -n "__fish_seen_subcommand_from metadata" -a "status contents audit explain updates manifest request request-update request-branch help"
complete -c stm -n "__fish_seen_subcommand_from system" -a "install update doctor fix status snapshot rollback launch purge help"
complete -c stm -n "__fish_seen_subcommand_from manifest" -a "repair help"
complete -c stm -n "__fish_seen_subcommand_from cloud" -l all -d "Sync all managed cloud saves"
complete -c stm -n "__fish_seen_subcommand_from cloud" -l account -r -d "Override CloudRedirect account ID"
complete -c stm -n "__fish_seen_subcommand_from cloud" -l dry-run -d "Preview prune without deleting"
complete -c stm -n "__fish_seen_subcommand_from cloud" -l force -d "Allow unmanaged or non-managed operations"
complete -c stm -n "__fish_seen_subcommand_from completion" -a "bash zsh fish"
complete -c stm -n "__fish_seen_subcommand_from report" -l copy -s c -d "Copy report to clipboard"
complete -c stm -n "__fish_seen_subcommand_from report" -l output -s o -r -d "Specify output filename"
complete -c stm -n "__fish_seen_subcommand_from report" -l logs -d "Print sanitized log tail"
complete -c stm -n "__fish_seen_subcommand_from doctor" -l status -d "Show install and snapshot state"
complete -c stm -n "__fish_seen_subcommand_from doctor" -l fix -d "Repair system drift or one app"
complete -c stm -n "__fish_seen_subcommand_from version" -l credits -d "Show upstream authors and community credits"
complete -c stm -n "__fish_seen_subcommand_from install" -l 64 -d "Force 64-bit installation"
complete -c stm -n "__fish_seen_subcommand_from launch" -l foreground -s f -d "Attach live terminal logs"
complete -c stm -n "__fish_seen_subcommand_from launch" -l fg -d "Attach live terminal logs"
complete -c stm -n "__fish_seen_subcommand_from add" -l install -s i -d "Queue native download"
complete -c stm -n "__fish_seen_subcommand_from add" -l post -d "Run post-install tasks"
complete -c stm -n "__fish_seen_subcommand_from add" -l lock -d "Honor imported setManifestid pins"
complete -c stm -n "__fish_seen_subcommand_from add" -l no-lock -d "Ignore imported setManifestid pins"
complete -c stm -n "__fish_seen_subcommand_from add" -l appid -r -d "Override imported AppID"
complete -c stm -n "__fish_seen_subcommand_from add" -l name -r -d "Override game name"
complete -c stm -n "__fish_seen_subcommand_from add" -l provider -r -a "hubcap luatools ryuu" -d "Preferred metadata provider"
complete -c stm -n "__fish_seen_subcommand_from add" -l library-only -d "Unlock in Steam without staging a download"
complete -c stm -n "__fish_seen_subcommand_from add" -l allow-incomplete -d "Continue despite blocking setup issues"
complete -c stm -n "__fish_seen_subcommand_from add" -l strict -d "Fail on setup warnings or blockers"
complete -c stm -n "__fish_seen_subcommand_from cheevo" -a "set-key key"
complete -c stm -n "__fish_seen_subcommand_from cheevo" -l key -r -d "Steam Web API key"
complete -c stm -n "__fish_seen_subcommand_from cheevo" -l api-key -r -d "Steam Web API key"
complete -c stm -n "__fish_seen_subcommand_from cheevo" -l lang -r -d "Schema language"
complete -c stm -n "__fish_seen_subcommand_from cheevo" -l force -s f -d "Overwrite existing schemas"
`
}
