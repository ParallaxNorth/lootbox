package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ParallaxNorth/lootbox/internal/state"
	"github.com/spf13/cobra"
)

func newShellInitCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "shell-init [bash|zsh]",
		Short: "Print shell integration that refreshes lootbox env vars automatically",
		Long: "Print shell code for interactive bash or zsh. Add this to your shell rc:\n" +
			"  eval \"$(lootbox shell-init bash)\"   # or zsh\n" +
			"The integration wraps the lootbox command so switching lootboxes (including\n" +
			"from the TUI) refreshes the current shell, and a prompt hook picks up changes\n" +
			"made from other terminals. It safely sources the generated env file (or\n" +
			"unsets lootbox variables if the env file was deactivated/removed).",
		Args: cobra.MaximumNArgs(1),
		// Do not load state or create the workspace on a fresh install.
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			shell := ""
			if len(args) == 1 {
				shell = strings.ToLower(strings.TrimSpace(args[0]))
			} else {
				shell = strings.ToLower(filepath.Base(os.Getenv("SHELL")))
			}
			envPath := state.EnvFilePath(state.StatePath())
			quoted := state.ShellQuote(envPath)
			var code string
			switch shell {
			case "bash":
				code = bashShellInit(quoted)
			case "zsh":
				code = zshShellInit(quoted)
			default:
				return fmt.Errorf("unsupported shell %q (supported: bash, zsh)", state.Sanitize(shell))
			}
			_, err := fmt.Fprint(cmd.OutOrStdout(), code)
			return err
		},
	}
	return cmd
}

func bashShellInit(quotedEnvPath string) string {
	return `# lootbox shell integration (bash)
# Add to ~/.bashrc:
#   eval "$(lootbox shell-init bash)"
__lootbox_default_env_file=` + quotedEnvPath + `

__lootbox_sync_env() {
    local __lb_env="${LOOTBOX_ENV_FILE:-$__lootbox_default_env_file}"
    if [ -r "$__lb_env" ]; then
        . "$__lb_env"
    else
        unset LB_TARGET LB_DOMAIN LB_IP LB_URL LB_USER LB_PASS LHOST LPORT
    fi
}

lootbox() {
    command lootbox "$@"
    local __lb_rc=$?
    __lootbox_sync_env
    return $__lb_rc
}

# Keep this terminal in sync if another terminal switches lootboxes.
case "$(declare -p PROMPT_COMMAND 2>/dev/null)" in
    "declare -a"*)
        __lootbox_has_hook=0
        for __lootbox_cmd in "${PROMPT_COMMAND[@]}"; do
            if [ "$__lootbox_cmd" = "__lootbox_sync_env" ]; then
                __lootbox_has_hook=1
            fi
        done
        if [ "$__lootbox_has_hook" -eq 0 ]; then
            PROMPT_COMMAND=("__lootbox_sync_env" "${PROMPT_COMMAND[@]}")
        fi
        unset __lootbox_has_hook __lootbox_cmd
        ;;
    *)
        case ";${PROMPT_COMMAND:-};" in
            *";__lootbox_sync_env;"*) ;;
            *)
                if [ -n "${PROMPT_COMMAND:-}" ]; then
                    PROMPT_COMMAND="__lootbox_sync_env; $PROMPT_COMMAND"
                else
                    PROMPT_COMMAND="__lootbox_sync_env"
                fi
                ;;
        esac
        ;;
esac
`
}

func zshShellInit(quotedEnvPath string) string {
	return `# lootbox shell integration (zsh)
# Add to ~/.zshrc:
#   eval "$(lootbox shell-init zsh)"
__lootbox_default_env_file=` + quotedEnvPath + `

__lootbox_sync_env() {
    local __lb_env="${LOOTBOX_ENV_FILE:-$__lootbox_default_env_file}"
    if [[ -r "$__lb_env" ]]; then
        source "$__lb_env"
    else
        unset LB_TARGET LB_DOMAIN LB_IP LB_URL LB_USER LB_PASS LHOST LPORT
    fi
}

lootbox() {
    command lootbox "$@"
    local __lb_rc=$?
    __lootbox_sync_env
    return $__lb_rc
}

autoload -Uz add-zsh-hook 2>/dev/null
if (( $+functions[add-zsh-hook] )); then
    add-zsh-hook precmd __lootbox_sync_env
else
    typeset -ga precmd_functions
    precmd_functions+=(__lootbox_sync_env)
fi
`
}
