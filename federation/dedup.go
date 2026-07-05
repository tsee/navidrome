package federation

import (
	"github.com/navidrome/navidrome/model"
)

// DeduplicateMediaFiles removes remote tracks that have a matching local equivalent
func DeduplicateMediaFiles(mfs model.MediaFiles) model.MediaFiles {
	// A map of hash -> bool to track local items
	localTracks := make(map[string]bool)
	for _, mf := range mfs {
		if mf.FederatedServerID == nil {
			// Title + Album + Artist serves as a rudimentary hash for dedup
			key := mf.Title + mf.Album + mf.Artist
			localTracks[key] = true
		}
	}

	result := make(model.MediaFiles, 0, len(mfs))
	for _, mf := range mfs {
		if mf.FederatedServerID != nil {
			key := mf.Title + mf.Album + mf.Artist
			if localTracks[key] {
				continue // Skip this remote track as we have a local one
			}
		}
		result = append(result, mf)
	}
	return result
}

// DeduplicateAlbums removes remote albums that have a matching local equivalent
func DeduplicateAlbums(albums model.Albums) model.Albums {
	localAlbums := make(map[string]bool)
	for _, a := range albums {
		if a.FederatedServerID == nil {
			key := a.Name + a.AlbumArtist
			localAlbums[key] = true
		}
	}

	result := make(model.Albums, 0, len(albums))
	for _, a := range albums {
		if a.FederatedServerID != nil {
			key := a.Name + a.AlbumArtist
			if localAlbums[key] {
				continue
			}
		}
		result = append(result, a)
	}
	return result
}

// DeduplicateArtists removes remote artists that have a matching local equivalent
func DeduplicateArtists(artists model.Artists) model.Artists {
	localArtists := make(map[string]bool)
	for _, a := range artists {
		if a.FederatedServerID == nil {
			localArtists[a.Name] = true
		}
	}

	result := make(model.Artists, 0, len(artists))
	for _, a := range artists {
		if a.FederatedServerID != nil {
			if localArtists[a.Name] {
				continue
			}
		}
		result = append(result, a)
	}
	return result
}
