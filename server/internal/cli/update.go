package cli

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/machiot/machiot/server/internal/updater"
)

func newUpdateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Check for and download Machiot releases from GitHub",
	}

	var dir string
	var yes bool

	checkCmd := &cobra.Command{
		Use:   "check",
		Short: "Check GitHub releases for a newer version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc := updater.New(updater.Options{
				Enabled:        true,
				Desktop:        true,
				Dir:            resolveUpdateDir(cmd, dir),
				CurrentVersion: Version,
			})
			defer svc.Close()
			st, err := svc.Check(cmd.Context())
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "Current version: %s\n", st.CurrentVersion)
			fmt.Fprintf(out, "Latest release:  %s (%s)\n", st.LatestVersion, st.AssetName)
			if st.ReleaseURL != "" {
				fmt.Fprintf(out, "Release URL:     %s\n", st.ReleaseURL)
			}
			switch {
			case st.State == updater.StateDownloaded:
				fmt.Fprintf(out, "Update ready at %s\n", st.DownloadedPath)
			case st.State == updater.StateAvailable:
				fmt.Fprintln(out, "A newer version is available. Run `machiotd update download` or `machiotd update install`.")
			case st.CurrentVersion == "dev":
				fmt.Fprintln(out, "Development build: skipping automatic update.")
			default:
				fmt.Fprintln(out, "You are up to date.")
			}
			return nil
		},
	}

	downloadCmd := &cobra.Command{
		Use:   "download",
		Short: "Download the latest release installer or archive",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc := updater.New(updater.Options{
				Enabled:        true,
				Desktop:        true,
				Dir:            resolveUpdateDir(cmd, dir),
				CurrentVersion: Version,
			})
			defer svc.Close()
			st, err := svc.Check(cmd.Context())
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if st.State == updater.StateIdle {
				fmt.Fprintf(out, "Already up to date (%s).\n", st.CurrentVersion)
				return nil
			}
			if st.State != updater.StateDownloaded {
				fmt.Fprintf(out, "Downloading %s (%s)...\n", st.LatestVersion, st.AssetName)
				st, err = svc.Download(cmd.Context())
				if err != nil {
					return err
				}
			}
			fmt.Fprintf(out, "Downloaded to %s\n", st.DownloadedPath)
			return nil
		},
	}
	downloadCmd.Flags().StringVar(&dir, "dir", "", "directory to save the downloaded release")

	installCmd := &cobra.Command{
		Use:   "install",
		Short: "Download (if needed) and launch the latest release installer",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc := updater.New(updater.Options{
				Enabled:        true,
				Desktop:        true,
				Dir:            resolveUpdateDir(cmd, dir),
				CurrentVersion: Version,
			})
			defer svc.Close()
			st, err := svc.Check(cmd.Context())
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if st.State == updater.StateIdle {
				fmt.Fprintf(out, "Already up to date (%s).\n", st.CurrentVersion)
				return nil
			}
			if st.State != updater.StateDownloaded {
				if !yes {
					fmt.Fprintf(out, "Machiot %s (%s) is available. Download and install? [y/N] ", st.LatestVersion, st.AssetName)
					line, _ := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
					ans := strings.ToLower(strings.TrimSpace(line))
					if ans != "y" && ans != "yes" {
						return nil
					}
				}
				fmt.Fprintf(out, "Downloading %s (%s)...\n", st.LatestVersion, st.AssetName)
				st, err = svc.Download(cmd.Context())
				if err != nil {
					return err
				}
			}
			res, err := svc.Install()
			if err != nil {
				return err
			}
			if res.Launched {
				fmt.Fprintf(out, "Launched installer: %s\n", res.Path)
			} else if res.Command != "" {
				fmt.Fprintf(out, "Downloaded to %s\nRun: %s\n", res.Path, res.Command)
			}
			return nil
		},
	}
	installCmd.Flags().StringVar(&dir, "dir", "", "directory to save the downloaded release")
	installCmd.Flags().BoolVarP(&yes, "yes", "y", false, "download without prompting")

	cmd.AddCommand(checkCmd, downloadCmd, installCmd)
	return cmd
}

func resolveUpdateDir(cmd *cobra.Command, flagDir string) string {
	if flagDir != "" {
		return flagDir
	}
	if d, _ := cmd.Root().PersistentFlags().GetString("data-dir"); d != "" {
		return filepath.Join(d, "updates")
	}
	if base, err := os.UserConfigDir(); err == nil {
		return filepath.Join(base, "machiot", "updates")
	}
	return filepath.Join("data", "updates")
}
