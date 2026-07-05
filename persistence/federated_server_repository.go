package persistence

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"time"

	. "github.com/Masterminds/squirrel"
	"github.com/deluan/rest"
	"github.com/navidrome/navidrome/model"
	"github.com/navidrome/navidrome/model/id"
	"github.com/pocketbase/dbx"
)

type federatedServerRepository struct {
	sqlRepository
}

func NewFederatedServerRepository(ctx context.Context, db dbx.Builder) model.FederatedServerRepository {
	r := &federatedServerRepository{}
	r.ctx = ctx
	r.db = db
	r.registerModel(&model.FederatedServer{}, map[string]filterFunc{
		"name": containsFilter("name"),
	})
	return r
}

func (r *federatedServerRepository) isPermitted() bool {
	user := loggedUser(r.ctx)
	return user.IsAdmin
}

func (r *federatedServerRepository) cleanupServerAssets(id string) error {
	// Delete bookmarks for songs
	if _, err := r.executeSQL(Delete("bookmark").Where("item_type = 'song' AND item_id IN (SELECT id FROM media_file WHERE federated_server_id = ?)", id)); err != nil {
		return err
	}

	// Delete annotations for songs, albums, and artists
	if _, err := r.executeSQL(Delete("annotation").Where("item_type = 'song' AND item_id IN (SELECT id FROM media_file WHERE federated_server_id = ?)", id)); err != nil {
		return err
	}
	if _, err := r.executeSQL(Delete("annotation").Where("item_type = 'album' AND item_id IN (SELECT id FROM album WHERE federated_server_id = ?)", id)); err != nil {
		return err
	}
	if _, err := r.executeSQL(Delete("annotation").Where("item_type = 'artist' AND item_id IN (SELECT id FROM artist WHERE federated_server_id = ?)", id)); err != nil {
		return err
	}

	// Delete playlist tracks referencing the media files
	if _, err := r.executeSQL(Delete("playlist_tracks").Where("media_file_id IN (SELECT id FROM media_file WHERE federated_server_id = ?)", id)); err != nil {
		return err
	}

	// Delete scrobbles
	if _, err := r.executeSQL(Delete("scrobbles").Where("media_file_id IN (SELECT id FROM media_file WHERE federated_server_id = ?)", id)); err != nil {
		return err
	}
	if _, err := r.executeSQL(Delete("scrobble_buffer").Where("media_file_id IN (SELECT id FROM media_file WHERE federated_server_id = ?)", id)); err != nil {
		return err
	}

	// Delete media files, albums, and artists
	if _, err := r.executeSQL(Delete("media_file").Where("federated_server_id = ?", id)); err != nil {
		return err
	}
	if _, err := r.executeSQL(Delete("album").Where("federated_server_id = ?", id)); err != nil {
		return err
	}
	if _, err := r.executeSQL(Delete("artist").Where("federated_server_id = ?", id)); err != nil {
		return err
	}

	return nil
}

func (r *federatedServerRepository) Delete(id string) error {
	if !r.isPermitted() {
		return rest.ErrPermissionDenied
	}

	if err := r.cleanupServerAssets(id); err != nil {
		return err
	}

	return r.delete(Eq{"id": id})
}

func (r *federatedServerRepository) FindByID(id string) (*model.FederatedServer, error) {
	sel := r.newSelect().Where(Eq{"id": id}).Columns("*")
	res := model.FederatedServer{}
	err := r.queryOne(sel, &res)
	return &res, err
}

func (r *federatedServerRepository) FindAll() ([]*model.FederatedServer, error) {
	sel := r.newSelect().Columns("*")
	res := make([]*model.FederatedServer, 0)
	err := r.queryAll(sel, &res)
	return res, err
}

func (r *federatedServerRepository) Put(server *model.FederatedServer, colsToUpdate ...string) error {
	if !r.isPermitted() {
		return rest.ErrPermissionDenied
	}

	server.UpdatedAt = time.Now()
	if server.ID == "" {
		server.CreatedAt = time.Now()
		server.ID = id.NewRandom()
	} else {
		existing, err := r.FindByID(server.ID)
		if err == nil && existing != nil {
			// Trigger cleanup when server is disabled
			if existing.Enabled && !server.Enabled {
				if err := r.cleanupServerAssets(server.ID); err != nil {
					return err
				}
			}
		}
	}

	if server.Password != "" {
		server.Salt = id.NewRandom()
		hash := md5.Sum([]byte(server.Password + server.Salt))
		server.Token = hex.EncodeToString(hash[:])
		server.Password = ""
	}

	if len(colsToUpdate) > 0 {
		colsToUpdate = append(colsToUpdate, "UpdatedAt")
	}
	_, err := r.put(server.ID, server, colsToUpdate...)
	return err
}

func (r *federatedServerRepository) Count(options ...rest.QueryOptions) (int64, error) {
	sql := r.newSelect(r.parseRestOptions(r.ctx, options...))
	return r.count(sql)
}

func (r *federatedServerRepository) EntityName() string {
	return "federated_server"
}

func (r *federatedServerRepository) NewInstance() any {
	return &model.FederatedServer{}
}

func (r *federatedServerRepository) Read(id string) (any, error) {
	return r.FindByID(id)
}

func (r *federatedServerRepository) ReadAll(options ...rest.QueryOptions) (any, error) {
	sel := r.newSelect(r.parseRestOptions(r.ctx, options...)).Columns("*")
	res := []*model.FederatedServer{}
	err := r.queryAll(sel, &res)
	return res, err
}

func (r *federatedServerRepository) Save(entity any) (string, error) {
	t := entity.(*model.FederatedServer)
	if !r.isPermitted() {
		return "", rest.ErrPermissionDenied
	}
	err := r.Put(t)
	if errors.Is(err, model.ErrNotFound) {
		return "", rest.ErrNotFound
	}
	return t.ID, err
}

func (r *federatedServerRepository) Update(id string, entity any, cols ...string) error {
	t := entity.(*model.FederatedServer)
	t.ID = id
	if !r.isPermitted() {
		return rest.ErrPermissionDenied
	}
	err := r.Put(t)
	if errors.Is(err, model.ErrNotFound) {
		return rest.ErrNotFound
	}
	return err
}

var _ model.FederatedServerRepository = (*federatedServerRepository)(nil)
var _ rest.Repository = (*federatedServerRepository)(nil)
var _ rest.Persistable = (*federatedServerRepository)(nil)
