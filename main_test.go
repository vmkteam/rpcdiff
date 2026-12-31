package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	oldSchema = `{"openrpc":"1.2.6","methods":[{"name":"books.Get","params":[]},{"name":"books.List","params":[]}]}`
	newSchema = `{"openrpc":"1.2.6","methods":[{"name":"books.Get","params":[]}]}`
)

func run(args ...string) (string, error) {
	var out bytes.Buffer

	cmd := newCommand()
	cmd.SetArgs(args)
	cmd.SetOut(&out)

	err := cmd.Execute()

	return out.String(), err
}

func TestRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.json") // an absolute path is not a URL
	require.NoError(t, os.WriteFile(path, []byte(oldSchema), 0o600))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/openrpc.json" {
			http.Error(w, oldSchema, http.StatusBadGateway) // a body that could be taken for a schema
			return
		}

		_, _ = w.Write([]byte(newSchema))
	}))
	defer srv.Close()

	t.Run("text", func(t *testing.T) {
		out, err := run("-o", path, "-n", srv.URL+"/openrpc.json")
		require.NoError(t, err)
		assert.Equal(t, "New schema has breaking changes: 1 breaking\n\nBreaking changes:\n- removed method: books.List\n", out)
	})

	t.Run("json", func(t *testing.T) {
		out, err := run("--old", path, "--new", srv.URL+"/openrpc.json", "--json")
		require.NoError(t, err)
		assert.JSONEq(t, `{"level":"breaking","breaking":1,"dangerous":0,"nonBreaking":0,
			"changes":[{"level":"breaking","action":"removed","object":"method","method":"books.List"}]}`, out)
	})

	t.Run("markdown", func(t *testing.T) {
		out, err := run("-o", path, "-n", srv.URL+"/openrpc.json", "--markdown")
		require.NoError(t, err)
		assert.Equal(t, "**New schema has breaking changes**: 1 breaking\n\n🔴 **Breaking changes**\n\n- removed method: `books.List`\n", out)
	})

	t.Run("two formats", func(t *testing.T) {
		_, err := run("-o", path, "-n", path, "--markdown", "--json")
		require.ErrorContains(t, err, "[json markdown]")
	})

	t.Run("no file", func(t *testing.T) {
		_, err := run("-o", path+".bak", "-n", path)
		require.ErrorIs(t, err, os.ErrNotExist)
	})

	t.Run("errors do not show secrets of the URL", func(t *testing.T) {
		closed := httptest.NewServer(http.NotFoundHandler())
		closed.Close()

		for host, want := range map[string]string{srv.URL: "502 Bad Gateway", closed.URL: "connect"} {
			u, err := url.Parse(host + "/missing?key=hunter2")
			require.NoError(t, err)

			u.User = url.UserPassword("reader", "hunter2")

			_, err = run("-o", path, "-n", u.String())
			require.ErrorContains(t, err, "read new schema: get "+host+"/missing: ")
			require.ErrorContains(t, err, want)
			assert.NotContains(t, err.Error(), "hunter2")
		}
	})

	t.Run("bad URL", func(t *testing.T) {
		_, err := run("-o", path, "-n", "http://reader:hunter2@example.com/%zz")
		require.EqualError(t, err, "read new schema: bad URL")
	})

	t.Run("no arguments", func(t *testing.T) {
		_, err := run()
		require.Error(t, err)
	})

	t.Run("unknown flag", func(t *testing.T) {
		_, err := run("-o", path, "-n", path, "--jsn")
		require.ErrorContains(t, err, "unknown flag")
	})
}
