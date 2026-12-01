package otter_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/darkweak/storages/core"
	"github.com/darkweak/storages/otter"
	"github.com/pierrec/lz4/v4"
	"go.uber.org/zap"
)

const (
	byteKey        = "MyByteKey"
	nonExistentKey = "NonExistentKey"
	baseValue      = "My first data"
)

func getOtterInstance() (core.Storer, error) {
	return otter.Factory(core.CacheProvider{}, zap.NewNop().Sugar(), 0)
}

// This test ensure that Otter options are override by the Souin configuration.
func TestCustomOtterConnectionFactory(t *testing.T) {
	instance, err := getOtterInstance()

	if nil != err {
		t.Error("Shouldn't have panic")
	}

	if nil == instance {
		t.Error("Otter should be instanciated")
	}
}

func TestOtterConnectionFactory(t *testing.T) {
	instance, err := getOtterInstance()

	if nil != err {
		t.Error("Shouldn't have panic")
	}

	if nil == instance {
		t.Error("Otter should be instanciated")
	}
}

func TestIShouldBeAbleToReadAndWriteDataInOtter(t *testing.T) {
	client, _ := getOtterInstance()

	_ = client.Set("Test", []byte(baseValue), time.Duration(20)*time.Second)
	time.Sleep(1 * time.Second)

	res := client.Get("Test")
	if len(res) == 0 {
		t.Errorf("Key %s should exist", baseValue)
	}

	if baseValue != string(res) {
		t.Errorf("%s not corresponding to %s", string(res), baseValue)
	}
}

func TestOtter_GetRequestInCache(t *testing.T) {
	client, _ := getOtterInstance()
	res := client.Get(nonExistentKey)

	if 0 < len(res) {
		t.Errorf("Key %s should not exist", nonExistentKey)
	}
}

func TestOtter_GetSetRequestInCache_OneByte(t *testing.T) {
	client, _ := getOtterInstance()
	_ = client.Set(byteKey, []byte("A"), time.Duration(20)*time.Second)
	time.Sleep(1 * time.Second)

	res := client.Get(byteKey)
	if len(res) == 0 {
		t.Errorf("Key %s should exist", byteKey)
	}

	if string(res) != "A" {
		t.Errorf("%s not corresponding to %v", res, 65)
	}
}

func TestOtter_SetRequestInCache_TTL(t *testing.T) {
	key := "MyEmptyKey"
	client, _ := getOtterInstance()
	value := []byte("Hello world")
	_ = client.Set(key, value, time.Duration(20)*time.Second)
	time.Sleep(1 * time.Second)

	newValue := client.Get(key)

	if len(newValue) != len(value) {
		t.Errorf("Key %s should be equals to %s, %s provided", key, value, newValue)
	}
}

func TestOtter_SetRequestInCache_Negative_TTL(t *testing.T) {
	client, _ := getOtterInstance()
	value := []byte("New value")
	_ = client.Set(byteKey, value, -1)

	time.Sleep(1 * time.Second)

	_ = client.Set(byteKey, value, time.Duration(20)*time.Second)
	time.Sleep(1 * time.Second)

	newValue := client.Get(byteKey)

	if len(newValue) != len(value) {
		t.Errorf("Key %s should be equals to %s, %s provided", byteKey, value, newValue)
	}
}

func TestOtter_DeleteRequestInCache(t *testing.T) {
	client, _ := getOtterInstance()
	client.Delete(byteKey)
	time.Sleep(1 * time.Second)

	if 0 < len(client.Get(byteKey)) {
		t.Errorf("Key %s should not exist", byteKey)
	}
}

func TestOtter_Init(t *testing.T) {
	client, _ := getOtterInstance()
	err := client.Init()

	if nil != err {
		t.Error("Impossible to init Otter provider")
	}
}

// TestOtter_SetMultiLevel_LargeValue tests that large values are not truncated
// when stored and retrieved via SetMultiLevel. This reproduces issue #41.
// See: https://github.com/darkweak/storages/issues/41
func TestOtter_SetMultiLevel_LargeValue(t *testing.T) {
	client, err := getOtterInstance()
	if err != nil {
		t.Fatalf("Failed to create otter instance: %v", err)
	}

	_ = client.Init()

	// Create a large value (5MB) to simulate the issue where large cached
	// responses were being truncated
	largeSize := 5 * 1024 * 1024

	largeValue := make([]byte, largeSize)
	for i := range largeValue {
		largeValue[i] = byte(i % 256)
	}

	key := "large_value_test"

	err = client.SetMultiLevel(key, key, largeValue, http.Header{}, "", time.Minute, key)
	if err != nil {
		t.Fatalf("Failed to set large value: %v", err)
	}

	// Retrieve and decompress
	compressed := client.Get(key)
	if compressed == nil {
		t.Fatal("Retrieved value is nil")
	}

	reader := lz4.NewReader(bytes.NewBuffer(compressed))

	decompressed := new(bytes.Buffer)
	if _, err := reader.WriteTo(decompressed); err != nil {
		t.Fatalf("Failed to decompress: %v", err)
	}

	retrieved := decompressed.Bytes()
	if len(retrieved) != len(largeValue) {
		t.Errorf("Data truncation: expected %d bytes, got %d bytes (%.2f%%)",
			len(largeValue), len(retrieved), float64(len(retrieved))/float64(len(largeValue))*100)
	}
}

// TestOtter_SetMultiLevel_KeepsResponseDuringStaleWindow tests that a response is still served as stale once it is no longer fresh.
func TestOtter_SetMultiLevel_KeepsResponseDuringStaleWindow(t *testing.T) {
	client, err := otter.Factory(core.CacheProvider{}, zap.NewNop().Sugar(), 3*time.Second)
	if err != nil {
		t.Fatalf("Failed to create otter instance: %v", err)
	}

	key := "stale_window_test"
	body := "stale body"
	response := []byte("HTTP/1.1 200 OK\r\nContent-Length: " + strconv.Itoa(len(body)) + "\r\n\r\n" + body)

	if err := client.SetMultiLevel(key, key, response, http.Header{}, "", time.Second, key); err != nil {
		t.Fatalf("Failed to set the response: %v", err)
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

	got, _ := io.ReadAll(stale.Body)
	if string(got) != body {
		t.Fatalf("the stale response returned the body %q", got)
	}
}
