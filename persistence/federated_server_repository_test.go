package persistence

import (
	"context"
	"time"

	"github.com/deluan/rest"
	"github.com/navidrome/navidrome/log"
	"github.com/navidrome/navidrome/model"
	"github.com/navidrome/navidrome/model/request"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/pocketbase/dbx"
)

var _ = Describe("FederatedServerRepository", func() {
	var repo model.FederatedServerRepository

	Describe("Admin User", func() {
		var ctx context.Context

		BeforeEach(func() {
			ctx = log.NewContext(context.TODO())
			ctx = request.WithUser(ctx, model.User{ID: "userid", UserName: "userid", IsAdmin: true})
			repo = NewFederatedServerRepository(ctx, GetDBXBuilder())
		})

		Describe("Put and Get", func() {
			It("successfully creates and retrieves an item", func() {
				server := &model.FederatedServer{
					Name: "Test Server",
					URL:  "https://test.server",
				}
				err := repo.Put(server)
				Expect(err).To(BeNil())
				Expect(server.ID).NotTo(BeEmpty())

				res, err := repo.FindByID(server.ID)
				Expect(err).To(BeNil())
				Expect(res.Name).To(Equal("Test Server"))
				Expect(res.URL).To(Equal("https://test.server"))

				_ = repo.Delete(server.ID)
			})

			It("hashes the password and generates a salt", func() {
				server := &model.FederatedServer{
					Name:     "Test Server",
					URL:      "https://test.server",
					Password: "supersecretpassword",
				}
				err := repo.Put(server)
				Expect(err).To(BeNil())
				Expect(server.ID).NotTo(BeEmpty())

				res, err := repo.FindByID(server.ID)
				Expect(err).To(BeNil())
				Expect(res.Salt).NotTo(BeEmpty())
				Expect(res.Token).NotTo(BeEmpty())
				Expect(res.Token).NotTo(Equal("supersecretpassword"))
				Expect(server.Password).To(BeEmpty()) // password should be cleared

				_ = repo.Delete(server.ID)
			})
		})

		Describe("FindAll", func() {
			It("returns all items from the DB", func() {
				server := &model.FederatedServer{
					Name: "Test Server 2",
					URL:  "https://test.server.2",
				}
				_ = repo.Put(server)

				all, err := repo.FindAll()
				Expect(err).To(BeNil())
				Expect(len(all)).To(BeNumerically(">=", 1))

				_ = repo.Delete(server.ID)
			})
		})

		Describe("Delete", func() {
			It("deletes existing item", func() {
				server := &model.FederatedServer{
					Name: "Test Server 3",
					URL:  "https://test.server.3",
				}
				_ = repo.Put(server)

				err := repo.Delete(server.ID)
				Expect(err).To(BeNil())

				_, err = repo.FindByID(server.ID)
				Expect(err).To(MatchError(model.ErrNotFound))
			})

			It("cascades delete to associated media files, albums, artists, bookmarks, annotations, and playlist tracks", func() {
				server := &model.FederatedServer{
					Name: "Cascade Server",
					URL:  "https://cascade.server",
				}
				err := repo.Put(server)
				Expect(err).To(BeNil())

				db := GetDBXBuilder()
				artistRepo := NewArtistRepository(ctx, db)
				albumRepo := NewAlbumRepository(ctx, db)
				mediaRepo := NewMediaFileRepository(ctx, db)

				artist := &model.Artist{
					ID:                "cascade-artist-id",
					Name:              "Cascade Artist",
					FederatedServerID: &server.ID,
				}
				err = artistRepo.Put(artist)
				Expect(err).To(BeNil())

				album := &model.Album{
					ID:                "cascade-album-id",
					Name:              "Cascade Album",
					FederatedServerID: &server.ID,
					LibraryID:         1,
				}
				err = albumRepo.Put(album)
				Expect(err).To(BeNil())

				media := &model.MediaFile{
					ID:                "cascade-media-id",
					Path:              "federation://cascade/media",
					FederatedServerID: &server.ID,
					LibraryID:         1,
					Title:             "Cascade Media",
				}
				err = mediaRepo.Put(media)
				Expect(err).To(BeNil())

				// Insert dummy bookmark
				_, err = db.Insert("bookmark", dbx.Params{
					"user_id":    "userid",
					"item_id":    media.ID,
					"item_type":  "song",
					"created_at": time.Now(),
					"updated_at": time.Now(),
				}).Execute()
				Expect(err).To(BeNil())

				// Insert dummy song, album, and artist annotations
				_, err = db.Insert("annotation", dbx.Params{
					"user_id":   "userid",
					"item_id":   media.ID,
					"item_type": "song",
				}).Execute()
				Expect(err).To(BeNil())

				_, err = db.Insert("annotation", dbx.Params{
					"user_id":   "userid",
					"item_id":   album.ID,
					"item_type": "album",
				}).Execute()
				Expect(err).To(BeNil())

				_, err = db.Insert("annotation", dbx.Params{
					"user_id":   "userid",
					"item_id":   artist.ID,
					"item_type": "artist",
				}).Execute()
				Expect(err).To(BeNil())

				// Insert dummy playlist & playlist track
				_, err = db.Insert("playlist", dbx.Params{
					"id":         "cascade-playlist-id",
					"name":       "Cascade Playlist",
					"owner_id":   "userid",
					"created_at": time.Now(),
					"updated_at": time.Now(),
				}).Execute()
				Expect(err).To(BeNil())

				_, err = db.Insert("playlist_tracks", dbx.Params{
					"id":            1,
					"playlist_id":   "cascade-playlist-id",
					"media_file_id": media.ID,
				}).Execute()
				Expect(err).To(BeNil())

				// Delete the federated server
				err = repo.Delete(server.ID)
				Expect(err).To(BeNil())

				// Verify that the federated server is deleted
				_, err = repo.FindByID(server.ID)
				Expect(err).To(MatchError(model.ErrNotFound))

				// Verify that the associated artist is deleted
				_, err = artistRepo.Get(artist.ID)
				Expect(err).To(MatchError(model.ErrNotFound))

				// Verify that the associated album is deleted
				_, err = albumRepo.Get(album.ID)
				Expect(err).To(MatchError(model.ErrNotFound))

				// Verify that the associated media file is deleted
				_, err = mediaRepo.Get(media.ID)
				Expect(err).To(MatchError(model.ErrNotFound))

				// Verify bookmarks are deleted
				var count int
				err = db.NewQuery("SELECT count(*) FROM bookmark WHERE item_id = 'cascade-media-id'").Row(&count)
				Expect(err).To(BeNil())
				Expect(count).To(Equal(0))

				// Verify annotations are deleted
				err = db.NewQuery("SELECT count(*) FROM annotation WHERE item_id IN ('cascade-media-id', 'cascade-album-id', 'cascade-artist-id')").Row(&count)
				Expect(err).To(BeNil())
				Expect(count).To(Equal(0))

				// Verify playlist tracks are deleted
				err = db.NewQuery("SELECT count(*) FROM playlist_tracks WHERE media_file_id = 'cascade-media-id'").Row(&count)
				Expect(err).To(BeNil())
				Expect(count).To(Equal(0))

				// Cleanup the playlist
				_, _ = db.Delete("playlist", dbx.HashExp{"id": "cascade-playlist-id"}).Execute()
			})

			It("cleans up associated media files, albums, and artists when server is disabled", func() {
				server := &model.FederatedServer{
					Name:    "Toggle Server",
					URL:     "https://toggle.server",
					Enabled: true,
				}
				err := repo.Put(server)
				Expect(err).To(BeNil())

				db := GetDBXBuilder()
				artistRepo := NewArtistRepository(ctx, db)
				albumRepo := NewAlbumRepository(ctx, db)
				mediaRepo := NewMediaFileRepository(ctx, db)

				artist := &model.Artist{
					ID:                "toggle-artist-id",
					Name:              "Toggle Artist",
					FederatedServerID: &server.ID,
				}
				err = artistRepo.Put(artist)
				Expect(err).To(BeNil())

				album := &model.Album{
					ID:                "toggle-album-id",
					Name:              "Toggle Album",
					FederatedServerID: &server.ID,
					LibraryID:         1,
				}
				err = albumRepo.Put(album)
				Expect(err).To(BeNil())

				media := &model.MediaFile{
					ID:                "toggle-media-id",
					Path:              "federation://toggle/media",
					FederatedServerID: &server.ID,
					LibraryID:         1,
					Title:             "Toggle Media",
				}
				err = mediaRepo.Put(media)
				Expect(err).To(BeNil())

				// Disable the federated server
				server.Enabled = false
				err = repo.Put(server)
				Expect(err).To(BeNil())

				// Verify that the federated server is still there and disabled
				srv, err := repo.FindByID(server.ID)
				Expect(err).To(BeNil())
				Expect(srv.Enabled).To(BeFalse())

				// Verify that the associated artist is deleted
				_, err = artistRepo.Get(artist.ID)
				Expect(err).To(MatchError(model.ErrNotFound))

				// Verify that the associated album is deleted
				_, err = albumRepo.Get(album.ID)
				Expect(err).To(MatchError(model.ErrNotFound))

				// Verify that the associated media file is deleted
				_, err = mediaRepo.Get(media.ID)
				Expect(err).To(MatchError(model.ErrNotFound))

				// Clean up the server
				_ = repo.Delete(server.ID)
			})
		})
	})

	Describe("Regular User", func() {
		BeforeEach(func() {
			ctx := log.NewContext(context.TODO())
			ctx = request.WithUser(ctx, model.User{ID: "userid", UserName: "userid", IsAdmin: false})
			repo = NewFederatedServerRepository(ctx, GetDBXBuilder())
		})

		Describe("Put", func() {
			It("fails to create item", func() {
				err := repo.Put(&model.FederatedServer{
					Name: "Test",
					URL:  "https://test",
				})
				Expect(err).To(Equal(rest.ErrPermissionDenied))
			})
		})
	})
})
