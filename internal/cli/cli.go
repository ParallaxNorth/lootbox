// Package cli implements the lootbox command-line interface.
package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"

	"github.com/ParallaxNorth/lootbox/internal/state"
	"github.com/ParallaxNorth/lootbox/internal/tui"
	"github.com/ParallaxNorth/lootbox/internal/version"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

type app struct {
	state     *state.State
	statePath string
	workspace *state.Workspace
	reveal    bool
}

func (a *app) describe(kind state.Kind, item state.Item) string {
	if a.reveal {
		return state.Describe(kind, item)
	}
	return state.DescribeMasked(kind, item)
}

// Main runs the CLI with args and returns the process exit code.
func Main(args []string) int {
	root := NewRootCmd()
	root.SetArgs(args)
	root.SetOut(os.Stdout)
	root.SetErr(os.Stderr)
	if err := root.Execute(); err != nil {
		if errors.Is(err, syscall.EPIPE) {
			return 0
		}
		fmt.Fprintf(os.Stderr, "lootbox: error: %v\n", err)
		return 1
	}
	return 0
}

// NewRootCmd builds the root command and all subcommands.
func NewRootCmd() *cobra.Command {
	a := &app{}
	root := &cobra.Command{
		Use:           "lootbox",
		Short:         "Manage pentest environment variables and loot",
		Long:          "lootbox manages active pentest variables (LB_IP, LB_URL,\nLB_USER/LB_PASS, LHOST, LPORT) through a JSON store, a generated\nshell env file, a CLI, and an interactive TUI.",
		Version:       version.Version,
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			ws, err := state.OpenWorkspace()
			if err != nil {
				return err
			}
			a.workspace = ws
			a.statePath = ws.ActivePath()
			loaded, err := state.Load(a.statePath)
			if err != nil {
				return err
			}
			a.state = loaded
			if err := state.SyncEnvFile(a.state, a.statePath); err != nil {
				return err
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTUI(a)
		},
	}
	root.PersistentFlags().BoolVar(&a.reveal, "reveal", false, "show passwords in command output")
	root.SetVersionTemplate("lootbox {{.Version}}\n")
	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return err
	})

	statusCmd := &cobra.Command{
		Use:     "status",
		Aliases: []string{"show"},
		Short:   "Show active values",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmdStatus(cmd.OutOrStdout(), a)
		},
	}
	root.AddCommand(statusCmd)

	root.AddCommand(newEncryptCmd(a), newDecryptCmd(a), newDeactivateCmd(a), newNukeCmd())
	root.AddCommand(newWorkspaceCmd(a))
	root.AddCommand(newShellInitCmd())

	envCmd := &cobra.Command{
		Use:   "env",
		Short: "Print shell exports for active values",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := io.WriteString(cmd.OutOrStdout(), a.state.ShellEnvScript())
			return err
		},
	}
	root.AddCommand(envCmd)

	tuiCmd := &cobra.Command{
		Use:   "tui",
		Short: "Browse and edit loot in an interactive TUI",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTUI(a)
		},
	}
	root.AddCommand(tuiCmd)

	root.AddCommand(newCollectionCmd(a, "host", []string{"hosts"}, state.KindHost))
	root.AddCommand(newCollectionCmd(a, "cred", []string{"c", "creds", "credentials"}, state.KindCredential))

	root.AddCommand(newSettingCmd(a, "lhost", []string{"lh"}, "LHOST (listening host)", "host/IP to listen on",
		func() string { return a.state.LHost },
		func(v string) (string, error) { return a.state.SetLHost(v) },
		func() { a.state.ClearLHost() }))
	root.AddCommand(newSettingCmd(a, "lport", []string{"lp"}, "LPORT (listening port)", "port (1-65535)",
		func() string { return a.state.LPort },
		func(v string) (string, error) { return a.state.SetLPort(v) },
		func() { a.state.ClearLPort() }))

	return root
}

func newSettingCmd(
	a *app,
	name string,
	aliases []string,
	short string,
	argHelp string,
	get func() string,
	set func(string) (string, error),
	clear func(),
) *cobra.Command {
	envName := strings.ToUpper(name)
	cmd := &cobra.Command{
		Use:     name,
		Aliases: aliases,
		Short:   "Set " + short,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			value := get()
			if value == "" {
				_, err := fmt.Fprintf(cmd.OutOrStdout(), "%s is unset\n", envName)
				return err
			}
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "%s=%s\n", envName, state.Sanitize(value))
			return err
		},
	}

	cmd.AddCommand(&cobra.Command{
		Use:   "show",
		Short: "Show " + envName,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			value := get()
			if value == "" {
				_, err := fmt.Fprintf(cmd.OutOrStdout(), "%s is unset\n", envName)
				return err
			}
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "%s=%s\n", envName, state.Sanitize(value))
			return err
		},
	})

	cmd.AddCommand(&cobra.Command{
		Use:   "set <value>",
		Short: "Set " + envName + " (" + argHelp + ")",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			value, err := set(args[0])
			if err != nil {
				return err
			}
			if err := state.Save(a.state, a.statePath); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s=%s\n", envName, value)
			return err
		},
	})

	cmd.AddCommand(&cobra.Command{
		Use:     "clear",
		Aliases: []string{"unset"},
		Short:   "Clear " + envName,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			clear()
			if err := state.Save(a.state, a.statePath); err != nil {
				return err
			}
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "Cleared %s\n", envName)
			return err
		},
	})

	return cmd
}

func newCollectionCmd(a *app, name string, aliases []string, kind state.Kind) *cobra.Command {
	label := kind.Label()
	cmd := &cobra.Command{
		Use:     name,
		Aliases: aliases,
		Short:   fmt.Sprintf("Manage %s entries", label),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return printCollection(cmd.OutOrStdout(), a.state, kind, a.reveal)
		},
	}

	// add
	var (
		note          string
		activate      bool
		password      string
		passAlt       string
		passwordStdin bool
		ipFlag        string
		urlFlag       string
		hashFlag      string
		domainFlag    string
	)
	addCmd := &cobra.Command{
		Use:   "add",
		Short: fmt.Sprintf("Add a %s entry", label),
	}
	if kind == state.KindCredential {
		addCmd.Use = "add <username>"
		addCmd.Args = cobra.ExactArgs(1)
		addCmd.Flags().StringVarP(&password, "password", "p", "", "password (prompted if omitted on a terminal; note: visible in shell history)")
		addCmd.Flags().StringVar(&passAlt, "pass", "", "alias for --password")
		addCmd.Flags().BoolVar(&passwordStdin, "password-stdin", false, "read password from stdin")
		addCmd.Flags().StringVar(&hashFlag, "hash", "", "password hash (for example NTLM/bcrypt)")
		addCmd.Flags().StringVar(&domainFlag, "domain", "", "domain/AD domain for the credential")
	} else {
		addCmd.Use = "add [value]"
		addCmd.Args = cobra.MaximumNArgs(1)
		addCmd.Flags().StringVarP(&ipFlag, "ip", "i", "", "IP address")
		addCmd.Flags().StringVarP(&urlFlag, "url", "u", "", "URL or domain")
	}
	addCmd.Flags().StringVar(&note, "note", "", "short note")
	addCmd.Flags().BoolVar(&activate, "active", false, "select the new entry as active")
	addCmd.RunE = func(cmd *cobra.Command, args []string) error {
		var (
			item state.Item
			err  error
		)
		if kind == state.KindCredential {
			flags := cmd.Flags()
			pw := password
			pwSet := flags.Changed("password") || flags.Changed("pass")
			if flags.Changed("pass") {
				pw = passAlt
			}
			if passwordStdin && pwSet {
				return errors.New("use either --password-stdin or --password, not both")
			}
			if passwordStdin {
				data, readErr := io.ReadAll(cmd.InOrStdin())
				if readErr != nil {
					return readErr
				}
				pw = strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
			} else if !pwSet {
				if term.IsTerminal(int(os.Stdin.Fd())) {
					fmt.Fprint(os.Stderr, "Password (blank for none): ")
					raw, readErr := term.ReadPassword(int(os.Stdin.Fd()))
					fmt.Fprintln(os.Stderr)
					if readErr != nil {
						return readErr
					}
					pw = string(raw)
				} else {
					pw = ""
				}
			}
			item, err = a.state.AddCredential(args[0], pw, hashFlag, domainFlag, note, activate)
		} else {
			ip, hostURL := ipFlag, urlFlag
			if len(args) == 1 {
				argIP, argURL := state.ClassifyHostValue(args[0])
				if argIP != "" {
					if ip != "" {
						return errors.New("IP address specified both positionally and with --ip")
					}
					ip = argIP
				} else {
					if hostURL != "" {
						return errors.New("URL specified both positionally and with --url")
					}
					hostURL = argURL
				}
			}
			item, err = a.state.AddHost(ip, hostURL, note, activate)
		}
		if err != nil {
			return err
		}
		if err := state.Save(a.state, a.statePath); err != nil {
			return err
		}
		active := a.state.ActiveID(kind)
		suffix := ""
		if active != nil && *active == item.ID {
			suffix = " (active)"
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "Added %s #%d: %s%s\n", label, item.ID, a.describe(kind, item), suffix)
		return err
	}
	cmd.AddCommand(addCmd)

	// list
	cmd.AddCommand(&cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   fmt.Sprintf("List %s entries", label),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return printCollection(cmd.OutOrStdout(), a.state, kind, a.reveal)
		},
	})

	// use
	cmd.AddCommand(&cobra.Command{
		Use:   "use <id>",
		Short: "Select an entry as active",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parseID(args[0])
			if err != nil {
				return err
			}
			item, err := a.state.Use(kind, id)
			if err != nil {
				return err
			}
			if err := state.Save(a.state, a.statePath); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Active %s is now #%d: %s\n", label, item.ID, a.describe(kind, item))
			return err
		},
	})

	// note
	cmd.AddCommand(&cobra.Command{
		Use:   "note <id> [text...]",
		Short: "Set or clear an entry note",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parseID(args[0])
			if err != nil {
				return err
			}
			text := strings.Join(args[1:], " ")
			item, err := a.state.SetNote(kind, id, text)
			if err != nil {
				return err
			}
			if err := state.Save(a.state, a.statePath); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Updated note for %s #%d\n", label, item.ID)
			return err
		},
	})

	// rm
	cmd.AddCommand(&cobra.Command{
		Use:     "rm <id>",
		Aliases: []string{"remove", "delete", "del"},
		Short:   "Delete an entry",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parseID(args[0])
			if err != nil {
				return err
			}
			item, err := a.state.Delete(kind, id)
			if err != nil {
				return err
			}
			if err := state.Save(a.state, a.statePath); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Removed %s #%d: %s\n", label, item.ID, a.describe(kind, item))
			return err
		},
	})

	// unset
	cmd.AddCommand(&cobra.Command{
		Use:     "unset",
		Aliases: []string{"clear", "none"},
		Short:   "Clear the active entry",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			a.state.Unset(kind)
			if err := state.Save(a.state, a.statePath); err != nil {
				return err
			}
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "Cleared active %s\n", label)
			return err
		},
	})

	if kind == state.KindHost {
		cmd.AddCommand(&cobra.Command{
			Use:   "combine <ip-host-id> <url-host-id>",
			Short: "Combine an IP-only host with a URL-only host",
			Args:  cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				idA, err := parseID(args[0])
				if err != nil {
					return err
				}
				idB, err := parseID(args[1])
				if err != nil {
					return err
				}
				item, err := a.state.CombineHosts(idA, idB)
				if err != nil {
					return err
				}
				if err := state.Save(a.state, a.statePath); err != nil {
					return err
				}
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "Combined hosts into #%d: %s\n", item.ID, a.describe(kind, item))
				return err
			},
		})
	}

	return cmd
}

func parseID(arg string) (int, error) {
	id, err := strconv.Atoi(arg)
	if err != nil {
		return 0, fmt.Errorf("invalid id '%s'", arg)
	}
	return id, nil
}

func printCollection(w io.Writer, s *state.State, kind state.Kind, reveal bool) error {
	entries := s.List(kind)
	if len(entries) == 0 {
		_, err := fmt.Fprintf(w, "No %ss yet.\n", kind.Label())
		return err
	}
	activeID := s.ActiveID(kind)
	for _, entry := range entries {
		marker := " "
		if activeID != nil && entry.ID == *activeID {
			marker = "*"
		}
		desc := state.DescribeMasked(kind, entry)
		if reveal {
			desc = state.Describe(kind, entry)
		}
		if _, err := fmt.Fprintf(w, "  %s #%-3d %s\n", marker, entry.ID, desc); err != nil {
			return err
		}
	}
	return nil
}

func cmdStatus(w io.Writer, a *app) error {
	s := a.state
	if _, err := fmt.Fprintf(w, "State: %s\nEnv:   %s\n\n", state.Sanitize(a.statePath), state.Sanitize(state.EnvFilePath(a.statePath))); err != nil {
		return err
	}
	if host := s.Active(state.KindHost); host != nil {
		note := ""
		if host.Note != "" {
			note = " - " + state.Sanitize(host.Note)
		}
		if host.IP != "" {
			if _, err := fmt.Fprintf(w, "LB_IP      #%d %s%s\n", host.ID, state.Sanitize(host.IP), note); err != nil {
				return err
			}
			note = ""
		} else {
			fmt.Fprintln(w, "LB_IP      (unset)")
		}
		if host.URL != "" {
			if _, err := fmt.Fprintf(w, "LB_URL     #%d %s%s\n", host.ID, state.Sanitize(host.URL), note); err != nil {
				return err
			}
		} else {
			fmt.Fprintln(w, "LB_URL     (unset)")
		}
	} else {
		fmt.Fprintln(w, "LB_IP      (unset)")
		fmt.Fprintln(w, "LB_URL     (unset)")
	}

	if cred := s.Active(state.KindCredential); cred != nil {
		note := ""
		if cred.Note != "" {
			note = " - " + state.Sanitize(cred.Note)
		}
		username := state.Sanitize(cred.Username)
		if cred.Domain != "" {
			username = state.Sanitize(cred.Domain) + `\` + username
		}
		if _, err := fmt.Fprintf(w, "LB_USER    #%d %s%s\n", cred.ID, username, note); err != nil {
			return err
		}
		password := cred.Password
		switch {
		case password == "":
			password = "(empty)"
		case !a.reveal:
			password = "••••••••"
		default:
			password = state.Sanitize(password)
		}
		if _, err := fmt.Fprintf(w, "LB_PASS    %s\n", password); err != nil {
			return err
		}
	} else {
		fmt.Fprintln(w, "LB_USER    (unset)")
		fmt.Fprintln(w, "LB_PASS    (unset)")
	}

	lhost := state.Sanitize(s.LHost)
	if lhost == "" {
		lhost = "(unset)"
	}
	lport := state.Sanitize(s.LPort)
	if lport == "" {
		lport = "(unset)"
	}
	if _, err := fmt.Fprintf(w, "LHOST   %s\nLPORT   %s\n", lhost, lport); err != nil {
		return err
	}
	return nil
}

var (
	stdinIsTerminal  = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }
	stdoutIsTerminal = func() bool { return term.IsTerminal(int(os.Stdout.Fd())) }
	runInteractive   = tui.Run
)

func runTUI(a *app) error {
	if !stdinIsTerminal() || !stdoutIsTerminal() {
		return errors.New("lootbox tui requires an interactive terminal")
	}
	return runInteractive(a.state, a.statePath)
}
