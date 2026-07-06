package federation

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/Masterminds/squirrel"
	"github.com/navidrome/navidrome/log"
	"github.com/navidrome/navidrome/model"
	"github.com/navidrome/navidrome/model/request"
)

type SyncJob struct {
	ds     model.DataStore
	server *model.FederatedServer
	client *Client
}

func NewSyncJob(ds model.DataStore, server *model.FederatedServer) *SyncJob {
	return &SyncJob{
		ds:     ds,
		server: server,
		client: NewClient(server),
	}
}

var (
	syncMutexes = make(map[string]*sync.Mutex)
	syncMapLock sync.Mutex
)

func getSyncLock(serverID string) *sync.Mutex {
	syncMapLock.Lock()
	defer syncMapLock.Unlock()
	if m, ok := syncMutexes[serverID]; ok {
		return m
	}
	m := &sync.Mutex{}
	syncMutexes[serverID] = m
	return m
}

//nolint:gocyclo
func (s *SyncJob) Run(ctx context.Context) error {
	lock := getSyncLock(s.server.ID)
	if !lock.TryLock() {
		log.Warn("Sync already in progress, aborting new sync request", "server", s.server.ID)
		return fmt.Errorf("sync already in progress")
	}
	defer lock.Unlock()

	admin, err := s.ds.User(ctx).FindFirstAdmin()
	if err == nil && admin != nil {
		ctx = request.WithUser(ctx, *admin)
	} else {
		ctx = request.WithUser(ctx, model.User{ID: "system", IsAdmin: true})
	}

	// Refresh server from DB to get latest Enabled value
	srv, err := s.ds.FederatedServer(ctx).FindByID(s.server.ID)
	if err == nil {
		s.server = srv
	}

	if !s.server.Enabled {
		return fmt.Errorf("sync failed: server is disabled")
	}

	log.Info("Starting federation sync", "server", s.server.Name)

	var syncErr error
	defer func() {
		s.server.LastSync = ptr(time.Now())
		if syncErr != nil {
			s.server.SyncStatus = "error"
			s.server.ErrorMessage = syncErr.Error()
		} else {
			s.server.SyncStatus = "success"
			s.server.ErrorMessage = ""
		}
		_ = s.ds.FederatedServer(ctx).Put(s.server)
	}()

	// Test connection
	if _, err := s.client.Ping(ctx); err != nil {
		syncErr = fmt.Errorf("ping failed: %w", err)
		return syncErr
	}

	for {
		changes, err := s.client.GetFederationChanges(ctx, s.server.LastSyncCursor)
		if err != nil {
			if err.Error() == "410 Gone" {
				log.Warn(ctx, "Cursor too old, resetting to 0 for full sync", "server", s.server.Name)
				s.server.LastSyncCursor = 0
				s.purge(ctx)
				continue
			}
			syncErr = fmt.Errorf("failed to get federation changes: %w", err)
			return syncErr
		}

		libID, err := s.getOrCreateVirtualLibrary(ctx)
		if err != nil {
			return fmt.Errorf("failed to get or create virtual library: %w", err)
		}

		err = s.ds.WithTxImmediate(func(tx model.DataStore) error {
			// Pre-fetch all local artists by name for deduplication
			artistNamesMap := make(map[string]bool)
			for _, a := range changes.Upserts.Artists {
				artistNamesMap[a.Name] = true
			}
			for _, t := range changes.Upserts.Tracks {
				if t.Artist != "" {
					artistNamesMap[t.Artist] = true
				}
				if t.AlbumArtist != "" {
					artistNamesMap[t.AlbumArtist] = true
				}
			}
			var artistNames []string
			for name := range artistNamesMap {
				artistNames = append(artistNames, name)
			}
			var existingArtists []model.Artist
			if len(artistNames) > 0 {
				existingArtists, _ = tx.Artist(ctx).GetAll(model.QueryOptions{Filters: squirrel.Eq{"artist.name": artistNames}})
			}
			existingArtistMap := make(map[string]string)
			for _, ea := range existingArtists {
				existingArtistMap[ea.Name] = ea.ID
			}

			artistIDMap := make(map[string]string)
			for _, artist := range changes.Upserts.Artists {
				remoteID := artist.ID
				if localID, ok := existingArtistMap[artist.Name]; ok {
					artistIDMap[remoteID] = localID
				} else {
					artist.ID = fmt.Sprintf("%s-%s", s.server.ID, artist.ID)
					artist.FederatedServerID = &s.server.ID
					artistIDMap[remoteID] = artist.ID
					existingArtistMap[artist.Name] = artist.ID
					if err := tx.Artist(ctx).Put(&artist); err != nil {
						log.Error(ctx, "Failed to upsert federated artist", "artistID", artist.ID, "err", err)
					}
				}
			}

			// Pre-fetch all local albums by name for deduplication
			albumNamesMap := make(map[string]bool)
			for _, a := range changes.Upserts.Albums {
				albumNamesMap[a.Name] = true
			}
			for _, t := range changes.Upserts.Tracks {
				if t.Album != "" {
					albumNamesMap[t.Album] = true
				}
			}
			var albumNames []string
			for name := range albumNamesMap {
				albumNames = append(albumNames, name)
			}
			var existingAlbums []model.Album
			if len(albumNames) > 0 {
				existingAlbums, _ = tx.Album(ctx).GetAll(model.QueryOptions{Filters: squirrel.Eq{"album.name": albumNames}})
			}
			type albumKey struct {
				name     string
				artistID string
			}
			existingAlbumMap := make(map[albumKey]string)
			for _, ea := range existingAlbums {
				existingAlbumMap[albumKey{ea.Name, ea.AlbumArtistID}] = ea.ID
			}

			albumIDMap := make(map[string]string)
			for _, album := range changes.Upserts.Albums {
				remoteID := album.ID
				if localArtistID, ok := artistIDMap[album.AlbumArtistID]; ok {
					album.AlbumArtistID = localArtistID
				} else if album.AlbumArtistID != "" {
					album.AlbumArtistID = fmt.Sprintf("%s-%s", s.server.ID, album.AlbumArtistID)
				}

				key := albumKey{album.Name, album.AlbumArtistID}
				if localID, ok := existingAlbumMap[key]; ok {
					albumIDMap[remoteID] = localID
				} else {
					album.ID = fmt.Sprintf("%s-%s", s.server.ID, album.ID)
					album.FederatedServerID = &s.server.ID
					album.LibraryID = libID
					albumIDMap[remoteID] = album.ID
					existingAlbumMap[key] = album.ID
					if err := tx.Album(ctx).Put(&album); err != nil {
						log.Error(ctx, "Failed to upsert federated album", "albumID", album.ID, "err", err)
					}
				}
			}

			// Pre-fetch all local tracks by title for deduplication
			trackTitles := make([]string, len(changes.Upserts.Tracks))
			for i, t := range changes.Upserts.Tracks {
				trackTitles[i] = t.Title
			}
			var existingTracks []model.MediaFile
			if len(trackTitles) > 0 {
				existingTracks, _ = tx.MediaFile(ctx).GetAll(model.QueryOptions{Filters: squirrel.Eq{"media_file.title": trackTitles}})
			}
			type trackKey struct {
				title    string
				albumID  string
				artistID string
			}
			existingTrackMap := make(map[trackKey]string)
			for _, et := range existingTracks {
				existingTrackMap[trackKey{et.Title, et.AlbumID, et.ArtistID}] = et.ID
			}

			for _, track := range changes.Upserts.Tracks {
				if localArtistID, ok := artistIDMap[track.ArtistID]; ok {
					track.ArtistID = localArtistID
				} else if localArtistID, ok := existingArtistMap[track.Artist]; ok {
					track.ArtistID = localArtistID
				} else if track.ArtistID != "" {
					track.ArtistID = fmt.Sprintf("%s-%s", s.server.ID, track.ArtistID)
				}

				// Same for AlbumArtist fallback
				albumArtistID := track.ArtistID
				if localArtistID, ok := existingArtistMap[track.AlbumArtist]; ok && track.AlbumArtist != "" {
					albumArtistID = localArtistID
				}
				track.AlbumArtistID = albumArtistID

				if localAlbumID, ok := albumIDMap[track.AlbumID]; ok {
					track.AlbumID = localAlbumID
				} else if localAlbumID, ok := existingAlbumMap[albumKey{track.Album, albumArtistID}]; ok {
					track.AlbumID = localAlbumID
				} else if track.AlbumID != "" {
					track.AlbumID = fmt.Sprintf("%s-%s", s.server.ID, track.AlbumID)
				}

				key := trackKey{track.Title, track.AlbumID, track.ArtistID}
				if _, ok := existingTrackMap[key]; ok {
					// Track exists locally, deduplicate
					continue
				}

				localTrackID := fmt.Sprintf("%s-%s", s.server.ID, track.ID)
				if existing, err := tx.MediaFile(ctx).Get(localTrackID); err == nil {
					track.CreatedAt = existing.CreatedAt
				}

				track.ID = localTrackID
				track.FederatedServerID = &s.server.ID
				track.LibraryID = libID
				track.Path = fmt.Sprintf("federation://%s/%s", s.server.ID, track.ID)

				existingTrackMap[key] = track.ID
				if err := tx.MediaFile(ctx).Put(&track); err != nil {
					log.Error(ctx, "Failed to upsert federated track", "trackID", track.ID, "err", err)
				}
			}

			// Process Deletions
			for _, idStr := range changes.Deletions.Artists {
				_ = tx.Artist(ctx).Delete(fmt.Sprintf("%s-%s", s.server.ID, idStr))
			}
			for _, idStr := range changes.Deletions.Albums {
				_ = tx.Album(ctx).Delete(fmt.Sprintf("%s-%s", s.server.ID, idStr))
			}
			for _, idStr := range changes.Deletions.Tracks {
				_ = tx.MediaFile(ctx).Delete(fmt.Sprintf("%s-%s", s.server.ID, idStr))
			}
			return nil
		})

		if err != nil {
			log.Error(ctx, "Transaction failed during federation sync", "server", s.server.Name, "err", err)
		}

		if changes.NextCursor == s.server.LastSyncCursor || changes.NextCursor == 0 {
			break
		}
		s.server.LastSyncCursor = changes.NextCursor
	}

	log.Info(ctx, "Completed federation sync", "server", s.server.Name)
	return nil
}

func PurgeFederatedServer(ctx context.Context, ds model.DataStore, serverID string) {
	log.Debug(ctx, "Pruning orphaned assets for federated server", "server", serverID)
	// Fetch the server, enable it temporarily so we can disable it and trigger the cleanup
	server, err := ds.FederatedServer(ctx).FindByID(serverID)
	if err == nil {
		server.Enabled = true
		_ = ds.FederatedServer(ctx).Put(server) // Ensure it's enabled
		server.Enabled = false
		_ = ds.FederatedServer(ctx).Put(server) // Disable it to trigger cleanupServerAssets
	}
}

func (s *SyncJob) purge(ctx context.Context) {
	PurgeFederatedServer(ctx, s.ds, s.server.ID)
}

func (s *SyncJob) getOrCreateVirtualLibrary(ctx context.Context) (int, error) {
	expectedPath := fmt.Sprintf("federation://%s", s.server.ID)

	// Fetch all libraries to see if ours exists
	libs, err := s.ds.Library(ctx).GetAll()
	if err != nil {
		return 0, err
	}

	for _, lib := range libs {
		if lib.Path == expectedPath {
			return lib.ID, nil
		}
	}

	// Create new library
	lib := model.Library{
		Name: fmt.Sprintf("Federated - %s", s.server.Name),
		Path: expectedPath,
	}

	if err := s.ds.Library(ctx).Put(&lib); err != nil {
		return 0, err
	}

	return lib.ID, nil
}

func ptr[T any](v T) *T {
	return &v
}
