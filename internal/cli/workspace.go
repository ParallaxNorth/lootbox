package cli

import (
	"fmt"
	"strings"

	"github.com/ParallaxNorth/lootbox/internal/state"
	"github.com/spf13/cobra"
)

func newWorkspaceCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "workspace",
		Aliases: []string{"ws", "lootboxes"},
		Short:   "Manage multiple lootbox collections",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return printWorkspaces(cmd, a)
		},
	}

	cmd.AddCommand(&cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List available lootboxes",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return printWorkspaces(cmd, a)
		},
	})

	cmd.AddCommand(&cobra.Command{
		Use:   "create <name>",
		Short: "Create a new lootbox and make it active",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := strings.Join(args, " ")
			lb, err := a.workspace.Create(name)
			if err != nil {
				return err
			}
			path := a.workspace.PathFor(lb.ID)
			loaded, err := state.Load(path)
			if err != nil {
				return err
			}
			if err := state.SyncEnvFile(loaded, path); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Created and activated lootbox '%s'\n", state.Sanitize(lb.Name))
			return err
		},
	})

	cmd.AddCommand(&cobra.Command{
		Use:   "use <name>",
		Short: "Switch to an existing lootbox",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(orig *cobra.Command, args []string) error {
			query := strings.Join(args, " ")
			lb, err := a.workspace.Resolve(query)
			if err != nil {
				return err
			}
			path := a.workspace.PathFor(lb.ID)
			loaded, err := state.Load(path)
			if err != nil {
				return err
			}
			oldActive := a.workspace.ActiveID()
			if _, err := a.workspace.SetActive(lb.ID); err != nil {
				return err
			}
			if err := state.SyncEnvFile(loaded, path); err != nil {
				if oldActive != lb.ID {
					_, _ = a.workspace.SetActive(oldActive)
				}
				return err
			}
			_, err = fmt.Fprintf(orig.OutOrStdout(), "Active lootbox is now '%s'\n", state.Sanitize(lb.Name))
			return err
		},
	})

	return cmd
}

func printWorkspaces(cmd *cobra.Command, a *app) error {
	if a.workspace == nil {
		return fmt.Errorf("workspace is not initialized")
	}
	active := a.workspace.ActiveID()
	for _, lb := range a.workspace.Lootboxes() {
		marker := " "
		if lb.ID == active {
			marker = "*"
		}
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "  %s %s\n", marker, state.Sanitize(lb.Name)); err != nil {
			return err
		}
	}
	return nil
}
