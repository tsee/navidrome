package artwork_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/navidrome/navidrome/core/artwork"
	"github.com/navidrome/navidrome/model"
	"github.com/navidrome/navidrome/tests"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type MockFederatedServerRepo struct {
	model.FederatedServerRepository
	server *model.FederatedServer
}

func (m *MockFederatedServerRepo) FindByID(id string) (*model.FederatedServer, error) {
	return m.server, nil
}

type MockMediaFileForArtworkRepo struct {
	model.MediaFileRepository
	mf *model.MediaFile
}

func (m *MockMediaFileForArtworkRepo) Get(id string) (*model.MediaFile, error) {
	return nil, model.ErrNotFound
}

func (m *MockMediaFileForArtworkRepo) GetAll(opt ...model.QueryOptions) (model.MediaFiles, error) {
	return model.MediaFiles{*m.mf}, nil
}

var _ = Describe("Federated Artwork", func() {
	It("should fetch and proxy federated artwork", func() {
		// 1. Create a dummy HTTP server that mimics Subsonic /rest/getCoverArt
		expectedArt := []byte("fake_image_data")
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			Expect(r.URL.Path).To(Equal("/rest/getCoverArt.view"))
			Expect(r.URL.Query().Get("id")).To(Equal("remote_song_id"))
			_, _ = w.Write(expectedArt)
		}))
		defer ts.Close()

		// 2. Setup mock datastore
		ds := &tests.MockDataStore{}

		// Setup the mocked federated server
		fedServerID := "server-1"
		ds.MockedFederatedServer = &MockFederatedServerRepo{
			server: &model.FederatedServer{
				ID:       fedServerID,
				URL:      ts.URL,
				Username: "testuser",
				Token:    "testtoken",
			},
		}

		// Mock Album
		album := &model.Album{
			ID:                "localalbumid",
			FederatedServerID: &fedServerID,
		}
		mockAlbumRepo := tests.CreateMockAlbumRepo()
		mockAlbumRepo.Data["localalbumid"] = album
		ds.MockedAlbum = mockAlbumRepo

		// Mock MediaFile to provide the remote ID
		ds.MockedMediaFile = &MockMediaFileForArtworkRepo{
			mf: &model.MediaFile{
				ID:   "localsongid",
				Path: "federation://" + fedServerID + "/remote_song_id",
			},
		}

		// 3. Initialize Artwork service
		cache := artwork.GetImageCache()
		ffmpeg := tests.NewMockFFmpeg("content from ffmpeg")
		aw := artwork.NewArtwork(ds, cache, ffmpeg, nil)

		r, _, err := aw.GetOrPlaceholder(context.Background(), "al-localalbumid", 0, false)
		Expect(err).ToNot(HaveOccurred())

		time.Sleep(100 * time.Millisecond) // Give tee reader time to write

		// Read the result
		result, err := io.ReadAll(r)
		Expect(err).ToNot(HaveOccurred())
		Expect(result).To(Equal(expectedArt))
	})
})
