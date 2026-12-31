package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/vmkteam/rpcdiff/pkg/diff"

	"github.com/spf13/cobra"
)

const httpTimeout = 30 * time.Second

var version = "" // set by goreleaser

var errBadURL = errors.New("bad URL")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := newCommand().ExecuteContext(ctx)

	stop()

	if err != nil {
		fmt.Fprintf(os.Stderr, "rpcdiff: %v\n", err)
		os.Exit(1)
	}
}

func newCommand() *cobra.Command {
	var (
		oldPath, newPath string
		asJSON, asMD     bool
		opts             diff.Options
	)

	cmd := &cobra.Command{
		Use:           "rpcdiff",
		Short:         "Compare two OpenRPC schemas and find changes that break clients",
		Example:       "  rpcdiff --old https://example.com/rpc/openrpc.json --new openrpc.json",
		Version:       appVersion(),
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			report, err := compare(cmd.Context(), oldPath, newPath, opts)
			if err != nil {
				return err
			}

			switch out := cmd.OutOrStdout(); {
			case asJSON:
				enc := json.NewEncoder(out)
				enc.SetIndent("", "  ")

				return enc.Encode(report)
			case asMD:
				_, err = io.WriteString(out, report.Markdown())
			default:
				_, err = io.WriteString(out, report.Text())
			}

			return err
		},
	}

	flags := cmd.Flags()
	flags.SortFlags = false
	flags.StringVarP(&oldPath, "old", "o", "", "path or URL of the old schema")
	flags.StringVarP(&newPath, "new", "n", "", "path or URL of the new schema")
	flags.BoolVar(&asJSON, "json", false, "print the report as JSON, for scripts")
	flags.BoolVar(&asMD, "markdown", false, "print the report as Markdown, for chats")
	flags.BoolVar(&opts.CompareMeta, "compare-meta", false, "compare info and servers of the schemas too")

	_ = cmd.MarkFlagRequired("old") // it fails only for an unknown flag
	_ = cmd.MarkFlagRequired("new")
	cmd.MarkFlagsMutuallyExclusive("json", "markdown")

	return cmd
}

func compare(ctx context.Context, oldPath, newPath string, opts diff.Options) (*diff.Report, error) {
	var (
		wg      sync.WaitGroup
		oldJSON []byte
		oldErr  error
	)

	wg.Go(func() { oldJSON, oldErr = read(ctx, oldPath) })

	newJSON, newErr := read(ctx, newPath)

	wg.Wait()

	if oldErr != nil {
		return nil, fmt.Errorf("read old schema: %w", oldErr)
	}

	if newErr != nil {
		return nil, fmt.Errorf("read new schema: %w", newErr)
	}

	return diff.Compare(oldJSON, newJSON, opts)
}

// read returns content of a file or a URL.
func read(ctx context.Context, path string) ([]byte, error) {
	if !strings.HasPrefix(path, "http://") && !strings.HasPrefix(path, "https://") {
		return os.ReadFile(path)
	}

	// Errors go to logs of CI, and a URL may have a password or a token in its query.
	u, err := url.Parse(path)
	if err != nil {
		return nil, errBadURL
	}

	public := url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}

	ctx, cancel := context.WithTimeout(ctx, httpTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, path, http.NoBody)
	if err != nil {
		return nil, errBadURL
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if urlErr, ok := errors.AsType[*url.Error](err); ok {
			err = urlErr.Err
		}

		return nil, fmt.Errorf("get %s: %w", public.String(), err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get %s: %s", public.String(), resp.Status)
	}

	return io.ReadAll(resp.Body)
}

func appVersion() string {
	if version != "" {
		return version
	}

	if info, ok := debug.ReadBuildInfo(); ok { // go install
		return info.Main.Version
	}

	return "unknown"
}
