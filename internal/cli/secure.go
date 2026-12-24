package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/ParallaxNorth/lootbox/internal/state"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func confirmYesNo(cmd *cobra.Command, yes bool, question string) error {
	if yes {
		return nil
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("refusing without --yes in non-interactive mode")
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "%s [y/N]: ", question)
	line, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	if answer == "y" || answer == "yes" {
		return nil
	}
	return errors.New("cancelled")
}

func confirmNukeCLI(cmd *cobra.Command, yes bool) error {
	if yes {
		return nil
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("refusing to nuke without --yes in non-interactive mode")
	}
	fmt.Fprint(cmd.ErrOrStderr(), "This will permanently shred the lootbox state store and env file.\nType NUKE to confirm: ")
	line, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if strings.TrimSpace(line) != "NUKE" {
		return errors.New("nuke cancelled")
	}
	return nil
}

func newEncryptCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "encrypt",
		Short: "Encrypt the state store at rest with a passphrase",
		Long: "Encrypt the state store at rest with AES-256-GCM using a key derived\n" +
			"from a passphrase with scrypt. Set LOOTBOX_PASSPHRASE or\n" +
			"LOOTBOX_PASSPHRASE_FILE for non-interactive use, otherwise lootbox\n" +
			"prompts on the terminal.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := state.Encrypt(a.state, a.statePath); err != nil {
				return err
			}
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "Encrypted state store: %s\n", state.Sanitize(a.statePath))
			return err
		},
	}
}

func newDecryptCmd(a *app) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "decrypt",
		Short: "Remove at-rest encryption from the state store",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !a.state.Encrypted() {
				return errors.New("state store is not encrypted")
			}
			if err := confirmYesNo(cmd, yes, "Decrypt the state store and remove at-rest encryption?"); err != nil {
				return err
			}
			if err := state.Decrypt(a.state, a.statePath); err != nil {
				return err
			}
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "Decrypted state store: %s\n", state.Sanitize(a.statePath))
			return err
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "skip confirmation prompt")
	return cmd
}

func newDeactivateCmd(a *app) *cobra.Command {
	var (
		yes   bool
		shell bool
	)
	cmd := &cobra.Command{
		Use:   "deactivate",
		Short: "Unset active values and remove the env file, keeping stored entries",
		Long: "Clear active target/domain/credential selections and LHOST/LPORT, and\n" +
			"remove the generated env file. Stored targets, domains, and credentials\n" +
			"are kept. Use --shell to print unset commands for eval.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := confirmYesNo(cmd, yes, "Deactivate lootbox (unset active env vars and remove env file; stored entries are kept)?"); err != nil {
				return err
			}
			if err := state.Deactivate(a.state, a.statePath); err != nil {
				return err
			}
			if shell {
				_, err := io.WriteString(cmd.OutOrStdout(), state.UnsetScript())
				return err
			}
			_, err := fmt.Fprintln(cmd.OutOrStdout(), "Deactivated environment: active values cleared and env file removed (stored entries kept).")
			return err
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "skip confirmation prompt")
	cmd.Flags().BoolVar(&shell, "shell", false, "print shell unset commands to stdout")
	return cmd
}

func newNukeCmd() *cobra.Command {
	var (
		yes   bool
		shell bool
	)
	cmd := &cobra.Command{
		Use:   "nuke",
		Short: "Securely shred and delete the state store and env file",
		Long: "Unset active values, then run shred (or a multi-pass overwrite fallback)\n" +
			"on the state store and generated env file and remove them. This destroys\n" +
			"all stored targets, domains, credentials, and settings.",
		Args: cobra.NoArgs,
		// Do not load or decrypt state: nuke only needs to destroy the files.
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := confirmNukeCLI(cmd, yes); err != nil {
				return err
			}
			if err := state.Nuke(state.StatePath()); err != nil {
				return err
			}
			if shell {
				_, err := io.WriteString(cmd.OutOrStdout(), state.UnsetScript())
				return err
			}
			_, err := fmt.Fprintln(cmd.OutOrStdout(), "Nuked lootbox: state store and env file securely removed.")
			return err
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "skip confirmation prompt")
	cmd.Flags().BoolVar(&shell, "shell", false, "print shell unset commands to stdout")
	return cmd
}
