package persistence

import (
	"context"

	"time"

	"github.com/navidrome/navidrome/log"
	"github.com/navidrome/navidrome/model"
	"github.com/navidrome/navidrome/model/request"
	"github.com/pocketbase/dbx"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("FederationChangesRepository", func() {
	var (
		ctx context.Context
		alr model.AlbumRepository
		arr model.ArtistRepository
		mfr model.MediaFileRepository
		fcr model.FederationChangesRepository
	)

	BeforeEach(func() {
		ctx = log.NewContext(context.TODO())
		ctx = request.WithUser(ctx, adminUser)
		conn := GetDBXBuilder()
		alr = NewAlbumRepository(ctx, conn)
		arr = NewArtistRepository(ctx, conn)
		mfr = NewMediaFileRepository(ctx, conn)
		fcr = NewFederationChangesRepository(ctx, conn)
	})

	It("returns new records when queried by cursor", func() {
		album := &model.Album{ID: "test-album-1", Name: "Test Album 1", LibraryID: 1}
		Expect(alr.Put(album)).To(Succeed())

		artist := &model.Artist{ID: "test-artist-1", Name: "Test Artist 1"}
		Expect(arr.Put(artist)).To(Succeed())

		mf := &model.MediaFile{ID: "test-mf-1", Path: "/path/to/mf1", Title: "MF 1", LibraryID: 1}
		Expect(mfr.Put(mf)).To(Succeed())

		changes, err := fcr.GetChanges(ctx, 0)
		Expect(err).ToNot(HaveOccurred())
		Expect(changes).ToNot(BeNil())

		albums := changes.Upserts.Albums
		artists := changes.Upserts.Artists
		tracks := changes.Upserts.Tracks

		Expect(len(albums)).To(BeNumerically(">=", 1))
		Expect(len(artists)).To(BeNumerically(">=", 1))
		Expect(len(tracks)).To(BeNumerically(">=", 1))

		Expect(changes.NextCursor).To(BeNumerically(">", int64(0)))

		// Delete the artist to generate a tombstone
		Expect(arr.Delete("test-artist-1")).To(Succeed())

		changes2, err := fcr.GetChanges(ctx, changes.NextCursor-1)
		Expect(err).ToNot(HaveOccurred())
		Expect(changes2.Deletions.Artists).To(ContainElement("test-artist-1"))

		// Cleanup
		Expect(alr.Delete("test-album-1")).To(Succeed())
		Expect(mfr.Delete("test-mf-1")).To(Succeed())
	})

	It("prunes tombstones correctly", func() {
		conn := GetDBXBuilder()
		artist := &model.Artist{ID: "test-artist-2", Name: "Test Artist 2"}
		Expect(arr.Put(artist)).To(Succeed())
		Expect(arr.Delete("test-artist-2")).To(Succeed())

		// Fetch tombstone manually to modify deleted_at
		var tombstoneID string
		Expect(conn.Select("entity_id").From("federation_tombstone").Where(dbx.HashExp{"entity_id": "test-artist-2"}).Row(&tombstoneID)).To(Succeed())

		// Set deleted_at to way in the past (e.g. 40 days ago)
		cutoff := time.Now().Add(-40 * 24 * time.Hour).Unix()
		_, err := conn.Update("federation_tombstone", dbx.Params{"deleted_at": cutoff - 1000}, dbx.HashExp{"entity_id": "test-artist-2"}).Execute()
		Expect(err).ToNot(HaveOccurred())

		count, err := fcr.PruneTombstones(ctx, cutoff)
		Expect(err).ToNot(HaveOccurred())
		Expect(count).To(BeNumerically("==", 1))

		// Ensure it's gone
		changes, err := fcr.GetChanges(ctx, 0)
		Expect(err).ToNot(HaveOccurred())
		Expect(changes.Deletions.Artists).ToNot(ContainElement("test-artist-2"))
	})
})
