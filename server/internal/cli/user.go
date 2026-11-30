package cli

import (
	"bufio"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/users"
)

func newUserCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "user", Short: "Manage users"}

	add := &cobra.Command{
		Use:   "add",
		Short: "Add a user to the default organisation",
		Long: "Add a user to the default organisation. On a terminal the password is asked for twice\n" +
			"without echo; otherwise it is the first line of stdin, for example\n" +
			"  printf '%s\\n' \"$PW\" | machiotd user add --email you@example.com --role owner",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			email, _ := cmd.Flags().GetString("email")
			roleName, _ := cmd.Flags().GetString("role")
			role, err := users.ParseRole(roleName)
			if err != nil {
				return err
			}
			pw, err := readPassword(cmd.InOrStdin(), cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			return withStore(cmd, func(pool *pgxpool.Pool, c config.Config, org orgs.Default) error {
				s := users.NewService(pool, c.Auth.SessionTTL)
				s.Events = audit.New(pool, slog.New(slog.NewTextHandler(cmd.ErrOrStderr(), nil)))
				u, err := s.Add(cmd.Context(), org.ID, email, pw, role)
				if err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "user %s added: %s (%s)\n", u.ID, u.Email, u.Role)
				return nil
			})
		},
	}
	add.Flags().String("email", "", "sign-in email address (required)")
	add.Flags().String("role", string(users.Viewer), "owner, admin, operator or viewer")
	_ = add.MarkFlagRequired("email")

	cmd.AddCommand(add)

	var resetEmail string
	reset := &cobra.Command{
		Use:   "reset-2fa",
		Short: "Turn off two-factor sign-in for a user who lost their authenticator",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withStore(cmd, func(pool *pgxpool.Pool, c config.Config, org orgs.Default) error {
				s := users.NewService(pool, c.Auth.SessionTTL)
				s.Events = audit.New(pool, slog.New(slog.NewTextHandler(cmd.ErrOrStderr(), nil)))
				u, err := s.ResetTOTP(cmd.Context(), org.ID, resetEmail)
				if err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "2FA reset for user %s (%s); they sign in with their password and can set it up again\n", u.ID, u.Email)
				return nil
			})
		},
	}
	reset.Flags().StringVar(&resetEmail, "email", "", "the user's email (required)")
	_ = reset.MarkFlagRequired("email")
	cmd.AddCommand(reset)
	return cmd
}

// readPassword asks twice without echo when in is a terminal, and otherwise
// reads the first line of in. The password is never written anywhere.
func readPassword(in io.Reader, prompt io.Writer) (string, error) {
	if f, ok := in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		ask := func(label string) ([]byte, error) {
			fmt.Fprint(prompt, label)
			b, err := term.ReadPassword(int(f.Fd()))
			fmt.Fprintln(prompt)
			return b, err
		}
		a, err := ask("Password: ")
		if err != nil {
			return "", err
		}
		b, err := ask("Repeat password: ")
		if err != nil {
			return "", err
		}
		if subtle.ConstantTimeCompare(a, b) != 1 {
			return "", errors.New("passwords do not match")
		}
		return string(a), nil
	}
	line, err := bufio.NewReader(in).ReadString('\n')
	switch {
	case errors.Is(err, io.EOF) && line == "":
		return "", errors.New("no password on stdin")
	case err != nil && !errors.Is(err, io.EOF):
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
