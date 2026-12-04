package argocd

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSyncAndGetSendTokenAndParseStatus(t *testing.T) {
	var syncCalled bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer tok", r.Header.Get("Authorization"))
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/applications/hello-dev/sync":
			syncCalled = true
			w.Write([]byte(`{}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/applications/hello-dev":
			w.Write([]byte(`{"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Token: "tok"}
	require.NoError(t, c.Sync(context.Background(), "hello-dev"))
	require.True(t, syncCalled)
	s, err := c.Get(context.Background(), "hello-dev")
	require.NoError(t, err)
	require.Equal(t, Status{Sync: "Synced", Health: "Healthy"}, s)
}

func TestErrorStatusIsReportedWithBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "application not found", http.StatusNotFound)
	}))
	defer srv.Close()
	_, err := (&Client{BaseURL: srv.URL, Token: "x"}).Get(context.Background(), "nope")
	require.ErrorContains(t, err, "404")
	require.ErrorContains(t, err, "application not found")
}
