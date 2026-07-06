package federation

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/navidrome/navidrome/conf"
	"github.com/navidrome/navidrome/model"
	"github.com/navidrome/navidrome/tests"
	"github.com/stretchr/testify/assert"
)

func TestTeeProxySeeking(t *testing.T) {
	// Create a dummy remote stream
	data := []byte("0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ")
	remoteStream := io.NopCloser(bytes.NewReader(data))

	// Create temporary files
	dir := t.TempDir()
	localPath := filepath.Join(dir, "test.cache")

	f, err := os.Create(localPath)
	assert.NoError(t, err)
	cacheReader, err := os.Open(localPath)
	assert.NoError(t, err)

	tp := &teeProxy{
		ctx:          context.Background(),
		remoteStream: remoteStream,
		cacheFile:    f,
		cacheReader:  cacheReader,
		localPath:    localPath,
		mf:           &model.MediaFile{Size: int64(len(data))},
	}
	defer tp.Close()

	// 1. Read first 5 bytes
	buf := make([]byte, 5)
	n, err := tp.Read(buf)
	assert.NoError(t, err)
	assert.Equal(t, 5, n)
	assert.Equal(t, "01234", string(buf))
	assert.Equal(t, int64(5), tp.writeOffset)

	// 2. Seek forward to byte 10 (fast-forward catch up)
	newOffset, err := tp.Seek(10, io.SeekStart)
	assert.NoError(t, err)
	assert.Equal(t, int64(10), newOffset)
	assert.Equal(t, int64(10), tp.writeOffset)

	// 3. Read 5 bytes from offset 10
	n, err = tp.Read(buf)
	assert.NoError(t, err)
	assert.Equal(t, 5, n)
	assert.Equal(t, "ABCDE", string(buf))
	assert.Equal(t, int64(15), tp.writeOffset)

	// 4. Seek backward to byte 2
	newOffset, err = tp.Seek(2, io.SeekStart)
	assert.NoError(t, err)
	assert.Equal(t, int64(2), newOffset)

	// 5. Read 5 bytes from offset 2 (should read from cache)
	n, err = tp.Read(buf)
	assert.NoError(t, err)
	assert.Equal(t, 5, n)
	assert.Equal(t, "23456", string(buf))

	// Cache should be intact
	assert.NotNil(t, tp.cacheFile)
}

func TestProxyArtwork(t *testing.T) {
	// Start a mock Subsonic server
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Contains(t, r.URL.Path, "getCoverArt")
		assert.Equal(t, "remote123", r.URL.Query().Get("id"))

		_, _ = w.Write([]byte("fake_image_data"))
	}))
	defer srv.Close()

	// Mock DB
	mockRepo := &mockFederatedServerRepo{
		server: &model.FederatedServer{
			ID:       "srv1",
			Name:     "Test Server",
			URL:      srv.URL,
			Token:    "token",
			Username: "admin",
		},
	}
	ds := &tests.MockDataStore{
		MockedFederatedServer: mockRepo,
	}

	conf.Server.CacheFolder = conf.NewDir(t.TempDir())

	ctx := context.Background()

	// Test proxying
	reader, err := ProxyArtwork(ctx, ds, "srv1", "remote123", 300)
	assert.NoError(t, err)
	assert.NotNil(t, reader)

	data, err := io.ReadAll(reader)
	assert.NoError(t, err)
	assert.Equal(t, "fake_image_data", string(data))
	reader.Close()

	// Verify it cached
	cacheDir := filepath.Join(conf.Server.CacheFolder.MustPath(), "federation_proxy")
	localPath := filepath.Join(cacheDir, "art_4e51846ecbb369c64b8908030ebe56bb1175dbfecebd343f2724139902086d33.jpg")
	assert.FileExists(t, localPath)

	cachedData, _ := os.ReadFile(localPath)
	assert.Equal(t, "fake_image_data", string(cachedData))

	// Request again to hit cache
	reader2, err := ProxyArtwork(ctx, ds, "srv1", "remote123", 300)
	assert.NoError(t, err)
	assert.NotNil(t, reader2)
	data2, _ := io.ReadAll(reader2)
	assert.Equal(t, "fake_image_data", string(data2))
	reader2.Close()
}

type mockFederatedServerRepo struct {
	model.FederatedServerRepository
	server *model.FederatedServer
}

func (m *mockFederatedServerRepo) FindByID(id string) (*model.FederatedServer, error) {
	if id == m.server.ID {
		return m.server, nil
	}
	return nil, os.ErrNotExist
}
