package federation_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/navidrome/navidrome/federation"
	"github.com/navidrome/navidrome/model"
	"github.com/navidrome/navidrome/tests"
	"github.com/stretchr/testify/assert"
)

type MockFedServerRepo struct {
	model.FederatedServerRepository
	server *model.FederatedServer
}

func (m *MockFedServerRepo) FindByID(id string) (*model.FederatedServer, error) {
	return m.server, nil
}
func (m *MockFedServerRepo) Put(srv *model.FederatedServer, s ...string) error {
	m.server = srv
	return nil
}
func (m *MockFedServerRepo) Delete(id string) error {
	m.server = nil
	return nil
}

type MockMediaFileRepo struct {
	model.MediaFileRepository
}

func (m *MockMediaFileRepo) Get(id string) (*model.MediaFile, error) {
	return nil, model.ErrNotFound
}
func (m *MockMediaFileRepo) FindByID(id string) (*model.MediaFile, error) {
	return nil, model.ErrNotFound
}
func (m *MockMediaFileRepo) Put(mf *model.MediaFile) error {
	return nil
}
func (m *MockMediaFileRepo) Delete(id string) error {
	return nil
}
func (m *MockMediaFileRepo) GetAll(opts ...model.QueryOptions) (model.MediaFiles, error) {
	return nil, nil
}

type MockArtistRepo struct {
	model.ArtistRepository
}

func (m *MockArtistRepo) Put(a *model.Artist, s ...string) error { return nil }
func (m *MockArtistRepo) Delete(id string) error                 { return nil }
func (m *MockArtistRepo) GetAll(opts ...model.QueryOptions) (model.Artists, error) {
	return nil, nil
}

type MockAlbumRepo struct {
	model.AlbumRepository
}

func (m *MockAlbumRepo) Put(a *model.Album) error { return nil }
func (m *MockAlbumRepo) Delete(id string) error   { return nil }
func (m *MockAlbumRepo) GetAll(opts ...model.QueryOptions) (model.Albums, error) {
	return nil, nil
}

func TestSyncJob(t *testing.T) {
	tests.Init(t, true)

	t.Run("SyncJob processes upserts and deletions", func(t *testing.T) {
		ds := &tests.MockDataStore{}

		mux := http.NewServeMux()
		mux.HandleFunc("/rest/ping.view", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","version":"1.16.1","type":"navidrome","serverVersion":"0.51.0"}}`))
		})

		mux.HandleFunc("/rest/getFederationChanges.view", func(w http.ResponseWriter, r *http.Request) {
			cursor := r.URL.Query().Get("cursor")
			if cursor == "0" {
				// Send some changes
				_, _ = w.Write([]byte(`{
					"nextCursor": 100,
					"upserts": {
						"tracks": [
							{"id": "track1", "title": "Test Track", "albumId": "album1", "artistId": "artist1"}
						],
						"albums": [
							{"id": "album1", "name": "Test Album", "artistId": "artist1"}
						],
						"artists": [
							{"id": "artist1", "name": "Test Artist"}
						]
					},
					"deletions": {
						"tracks": [],
						"albums": [],
						"artists": []
					}
				}`))
			} else if cursor == "100" {
				_, _ = w.Write([]byte(`{
					"nextCursor": 100,
					"upserts": {},
					"deletions": {}
				}`))
			} else {
				w.WriteHeader(http.StatusGone)
			}
		})

		ts := httptest.NewServer(mux)
		defer ts.Close()

		server := &model.FederatedServer{
			ID:       "test-server-id",
			Name:     "Test Server",
			URL:      ts.URL,
			Username: "admin",
			Password: "password",
			Enabled:  true,
		}

		ds.MockedFederatedServer = &MockFedServerRepo{server: server}
		ds.MockedMediaFile = &MockMediaFileRepo{}
		ds.MockedArtist = &MockArtistRepo{}
		ds.MockedAlbum = &MockAlbumRepo{}

		job := federation.NewSyncJob(ds, server)
		err := job.Run(context.Background())
		assert.NoError(t, err)

		assert.Equal(t, int64(100), server.LastSyncCursor)
		assert.Equal(t, "success", server.SyncStatus)
	})

	t.Run("SyncJob handles 410 Gone", func(t *testing.T) {
		ds := &tests.MockDataStore{}

		mux := http.NewServeMux()
		mux.HandleFunc("/rest/ping.view", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok"}}`))
		})

		callCount := 0
		mux.HandleFunc("/rest/getFederationChanges.view", func(w http.ResponseWriter, r *http.Request) {
			cursor := r.URL.Query().Get("cursor")
			if cursor == "50" && callCount == 0 {
				callCount++
				w.WriteHeader(http.StatusGone)
				return
			}
			_, _ = w.Write([]byte(`{
				"nextCursor": 100,
				"upserts": {},
				"deletions": {}
			}`))
		})

		ts := httptest.NewServer(mux)
		defer ts.Close()

		server := &model.FederatedServer{
			ID:             "test-server-id",
			Name:           "Test Server",
			URL:            ts.URL,
			Username:       "admin",
			Password:       "password",
			Enabled:        true,
			LastSyncCursor: 50,
		}

		ds.MockedFederatedServer = &MockFedServerRepo{server: server}
		ds.MockedMediaFile = &MockMediaFileRepo{}
		ds.MockedArtist = &MockArtistRepo{}
		ds.MockedAlbum = &MockAlbumRepo{}

		job := federation.NewSyncJob(ds, server)
		err := job.Run(context.Background())
		assert.NoError(t, err)

		assert.Equal(t, int64(100), server.LastSyncCursor)
		assert.Equal(t, "success", server.SyncStatus)
	})
}
