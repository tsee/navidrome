package persistence

import (
	"context"

	"github.com/Masterminds/squirrel"
	"github.com/navidrome/navidrome/model"
	"github.com/pocketbase/dbx"
)

type federationChangesRepository struct {
	sqlRepository
}

func NewFederationChangesRepository(ctx context.Context, db dbx.Builder) model.FederationChangesRepository {
	return &federationChangesRepository{sqlRepository{db: db, ctx: ctx, tableName: "federation_tombstone"}}
}

func (r *federationChangesRepository) GetChanges(ctx context.Context, cursor int64) (*model.FederationChanges, error) {
	// Query MediaFiles
	mediaFiles, err := NewMediaFileRepository(ctx, r.db).GetAll(model.QueryOptions{
		Filters: squirrel.And{
			squirrel.GtOrEq{"media_file.federation_updated_at": cursor},
			squirrel.Eq{"media_file.federated_server_id": nil},
		},
		Sort:  "media_file.federation_updated_at",
		Order: "ASC",
		Max:   1000,
	})
	if err != nil {
		return nil, err
	}

	// Query Albums
	albums, err := NewAlbumRepository(ctx, r.db).GetAll(model.QueryOptions{
		Filters: squirrel.And{
			squirrel.GtOrEq{"album.federation_updated_at": cursor},
			squirrel.Eq{"album.federated_server_id": nil},
		},
		Sort:  "album.federation_updated_at",
		Order: "ASC",
		Max:   1000,
	})
	if err != nil {
		return nil, err
	}

	// Query Artists
	artists, err := NewArtistRepository(ctx, r.db).GetAll(model.QueryOptions{
		Filters: squirrel.And{
			squirrel.GtOrEq{"artist.federation_updated_at": cursor},
			squirrel.Eq{"artist.federated_server_id": nil},
		},
		Sort:  "artist.federation_updated_at",
		Order: "ASC",
		Max:   1000,
	})
	if err != nil {
		return nil, err
	}

	// Query Tombstones
	type Tombstone struct {
		EntityType string `db:"entity_type"`
		EntityID   string `db:"entity_id"`
		DeletedAt  int64  `db:"deleted_at"`
	}
	var tombstones []Tombstone
	err = r.db.Select("*").
		From("federation_tombstone").
		Where(dbx.NewExp("deleted_at >= {:cursor}", dbx.Params{"cursor": cursor})).
		OrderBy("deleted_at ASC").
		Limit(1000).
		All(&tombstones)
	if err != nil {
		return nil, err
	}

	var deletedTracks, deletedAlbums, deletedArtists []string
	for _, t := range tombstones {
		switch t.EntityType {
		case "track":
			deletedTracks = append(deletedTracks, t.EntityID)
		case "album":
			deletedAlbums = append(deletedAlbums, t.EntityID)
		case "artist":
			deletedArtists = append(deletedArtists, t.EntityID)
		}
	}

	// Find the maximum timestamp among all fetched records to determine nextCursor
	// If any stream hits its limit (1000), we must not advance the cursor past its max timestamp,
	// otherwise we would skip the remaining records in that stream.
	overallMax := cursor

	mfMax := cursor
	for _, m := range mediaFiles {
		if m.FederationUpdatedAt > mfMax {
			mfMax = m.FederationUpdatedAt
		}
		if m.FederationUpdatedAt > overallMax {
			overallMax = m.FederationUpdatedAt
		}
	}

	alMax := cursor
	for _, a := range albums {
		if a.FederationUpdatedAt > alMax {
			alMax = a.FederationUpdatedAt
		}
		if a.FederationUpdatedAt > overallMax {
			overallMax = a.FederationUpdatedAt
		}
	}

	arMax := cursor
	for _, a := range artists {
		if a.FederationUpdatedAt > arMax {
			arMax = a.FederationUpdatedAt
		}
		if a.FederationUpdatedAt > overallMax {
			overallMax = a.FederationUpdatedAt
		}
	}

	tMax := cursor
	for _, t := range tombstones {
		if t.DeletedAt > tMax {
			tMax = t.DeletedAt
		}
		if t.DeletedAt > overallMax {
			overallMax = t.DeletedAt
		}
	}

	nextCursor := overallMax
	if len(mediaFiles) == 1000 && mfMax < nextCursor {
		nextCursor = mfMax
	}
	if len(albums) == 1000 && alMax < nextCursor {
		nextCursor = alMax
	}
	if len(artists) == 1000 && arMax < nextCursor {
		nextCursor = arMax
	}
	if len(tombstones) == 1000 && tMax < nextCursor {
		nextCursor = tMax
	}

	return &model.FederationChanges{
		NextCursor: nextCursor,
		Upserts: model.FederationChangesUpserts{
			Tracks:  mediaFiles,
			Albums:  albums,
			Artists: artists,
		},
		Deletions: model.FederationChangesDeletions{
			Tracks:  deletedTracks,
			Albums:  deletedAlbums,
			Artists: deletedArtists,
		},
	}, nil
}

func (r *federationChangesRepository) PruneTombstones(ctx context.Context, cutoff int64) (int64, error) {
	result, err := r.db.Delete("federation_tombstone", dbx.NewExp("deleted_at < {:cutoff}", dbx.Params{"cutoff": cutoff})).Execute()
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
