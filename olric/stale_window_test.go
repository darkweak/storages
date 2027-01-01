package olric_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/darkweak/storages/core"
	"github.com/darkweak/storages/olric"
	"go.uber.org/zap"
)

func newStaleStorer(t *testing.T, stale time.Duration) core.Storer {
	t.Helper()

	address := os.Getenv("OLRIC_ADDRESS")
	if address == "" {
		address = defaultAddress
	}

	client, err := olric.Factory(core.CacheProvider{URL: address}, zap.NewNop().Sugar(), stale)
	if err != nil {
		t.Skipf("no olric reachable, skipping: %v", err)
	}

	if err := client.Init(); err != nil {
		t.Skipf("no olric reachable, skipping: %v", err)
	}

	t.Cleanup(func() { _ = client.Reset() })

	return client
}

// A response has to stay readable until the stale deadline its mapping
// advertises, not only for its fresh lifetime.
// See https://github.com/darkweak/storages/issues/70.
func TestOlric_SetMultiLevel_KeepsResponseDuringStaleWindow(t *testing.T) {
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
