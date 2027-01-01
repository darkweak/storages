package simplefs_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/darkweak/storages/core"
	"github.com/darkweak/storages/simplefs"
	"go.uber.org/zap"
)

func newStaleStorer(t *testing.T, stale time.Duration) core.Storer {
	t.Helper()

	client, err := simplefs.Factory(core.CacheProvider{Path: t.TempDir()}, zap.NewNop().Sugar(), stale)
	if err != nil {
		t.Skipf("no simplefs reachable, skipping: %v", err)
	}

	if err := client.Init(); err != nil {
		t.Skipf("no simplefs reachable, skipping: %v", err)
	}

	t.Cleanup(func() { _ = client.Reset() })

	return client
}

// A response has to stay readable until the stale deadline its mapping
// advertises, not only for its fresh lifetime.
// See https://github.com/darkweak/storages/issues/70.
func TestSimplefs_SetMultiLevel_KeepsResponseDuringStaleWindow(t *testing.T) {
	client := newStaleStorer(t, time.Minute)
	key := "stale_window_" + strconv.FormatInt(time.Now().UnixNano(), 10)

	t.Cleanup(func() {
		client.Delete(key)
		client.Delete(core.MappingKeyPrefix + key)
	})

	response := []byte("HTTP/1.1 200 OK\r\nContent-Length: 5\r\n\r\nstale")
	if err := client.SetMultiLevel(key, key, response, http.Header{}, "", time.Second, key); err != nil {
		t.Fatalf("impossible to store the response: %v", err)
	}

	time.Sleep(2 * time.Second)

	request := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil)

	fresh, stale := client.GetMultiLevel(key, request, new(core.Revalidator))
	if fresh != nil {
		t.Fatal("the response should no longer be fresh")
	}

	if stale == nil {
		t.Fatal("the response should still be served as stale within the stale window")
	}

	if body, _ := io.ReadAll(stale.Body); string(body) != "stale" {
		t.Fatalf("unexpected stale body %q", body)
	}
}

func TestSimplefs_Init_RestoresStaleResponses(t *testing.T) {
	dir := t.TempDir()
	factory := func() core.Storer {
		client, err := simplefs.Factory(core.CacheProvider{Path: dir}, zap.NewNop().Sugar(), time.Minute)
		if err != nil {
			t.Fatal(err)
		}

		if err := client.Init(); err != nil {
			t.Fatal(err)
		}

		return client
	}

	response := []byte("HTTP/1.1 200 OK\r\nContent-Length: 5\r\n\r\nstale")
	if err := factory().SetMultiLevel("key", "key", response, http.Header{}, "", 50*time.Millisecond, "key"); err != nil {
		t.Fatal(err)
	}

	time.Sleep(100 * time.Millisecond)

	request := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil)
	if _, stale := factory().GetMultiLevel("key", request, new(core.Revalidator)); stale == nil {
		t.Fatal("a response within its stale window should survive a restart")
	}
}
