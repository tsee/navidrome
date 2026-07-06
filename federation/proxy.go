package federation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dustin/go-humanize"
	"github.com/navidrome/navidrome/conf"
	"github.com/navidrome/navidrome/log"
	"github.com/navidrome/navidrome/model"

	sq "github.com/Masterminds/squirrel"
)

// ProxyStream streams a federated media file from the remote server, caching it locally
// via a TeeReader. When the stream completes, it updates the MediaFile's Path to the
// local cache file.
func ProxyStream(ctx context.Context, ds model.DataStore, mf *model.MediaFile) (io.ReadCloser, error) {
	if mf.FederatedServerID == nil {
		return nil, errors.New("not a federated file")
	}

	// If it's already cached, check if the file still exists
	if !strings.HasPrefix(mf.Path, "federation://") {
		f, err := os.Open(mf.Path)
		if err == nil {
			return f, nil
		}
		// File is missing or unreadable, fall back to downloading
		log.Warn(ctx, "Cached federated file not found or unreadable, redownloading", "path", mf.Path, "error", err)
	}

	server, err := ds.FederatedServer(ctx).FindByID(*mf.FederatedServerID)
	if err != nil {
		return nil, err
	}

	client := NewClient(server)

	// Extract remote ID from deterministic ID (e.g., serverID-remoteID)
	remoteID := strings.TrimPrefix(mf.ID, *mf.FederatedServerID+"-")

	remoteStream, size, err := client.Stream(ctx, remoteID)
	if err != nil {
		return nil, err
	}

	if size > 0 && mf.Size == 0 {
		mf.Size = size
		_ = ds.MediaFile(ctx).Put(mf)
	}

	cacheDir := filepath.Join(conf.Server.CacheFolder.MustPath(), "federation_proxy")
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		log.Warn(ctx, "Failed to create federation proxy cache directory, proxying without caching", err)
		return remoteStream, nil //nolint:nilerr
	}

	hash := sha256.Sum256([]byte(mf.ID))
	hashStr := hex.EncodeToString(hash[:])

	// Sanitize mf.Suffix to prevent path traversal
	safeSuffix := filepath.Base(mf.Suffix)
	if strings.Contains(safeSuffix, ".") {
		safeSuffix = strings.TrimPrefix(filepath.Ext("."+safeSuffix), ".")
	}
	if safeSuffix == "" {
		safeSuffix = "mp3" // fallback
	}

	localPath := filepath.Join(cacheDir, hashStr+"."+safeSuffix)
	tmpPath := localPath + ".tmp"
	f, err := os.Create(tmpPath)
	if err != nil {
		log.Warn(ctx, "Failed to create federation proxy cache file, proxying without caching", err)
		return remoteStream, nil //nolint:nilerr
	}

	cacheReader, err := os.Open(tmpPath)
	if err != nil {
		log.Warn(ctx, "Failed to open cache reader", err)
		f.Close()
		os.Remove(tmpPath)
		return remoteStream, nil //nolint:nilerr
	}

	return &teeProxy{
		ctx:          ctx,
		ds:           ds,
		remoteStream: remoteStream,
		cacheFile:    f,
		cacheReader:  cacheReader,
		localPath:    localPath,
		tmpPath:      tmpPath,
		mf:           mf,
	}, nil
}

// ProxyArtwork fetches and caches federated album art
func ProxyArtwork(ctx context.Context, ds model.DataStore, serverID, remoteID string, size int) (io.ReadCloser, error) {
	cacheDir := filepath.Join(conf.Server.CacheFolder.MustPath(), "federation_proxy")
	_ = os.MkdirAll(cacheDir, 0755)

	cacheKey := "art_" + serverID + "_" + remoteID
	if size > 0 {
		cacheKey += "_" + strconv.Itoa(size)
	}
	hash := sha256.Sum256([]byte(cacheKey))
	hashStr := hex.EncodeToString(hash[:])
	localPath := filepath.Join(cacheDir, "art_"+hashStr+".jpg")

	if f, err := os.Open(localPath); err == nil {
		return f, nil
	}

	server, err := ds.FederatedServer(ctx).FindByID(serverID)
	if err != nil {
		return nil, err
	}

	client := NewClient(server)
	remoteStream, err := client.GetCoverArt(ctx, remoteID, size)
	if err != nil {
		return nil, err
	}

	tmpPath := localPath + ".tmp"
	f, err := os.Create(tmpPath)
	if err != nil {
		return remoteStream, nil //nolint:nilerr
	}

	cacheReader, err := os.Open(tmpPath)
	if err != nil {
		log.Warn(ctx, "Failed to open cache reader for artwork", err)
		f.Close()
		os.Remove(tmpPath)
		return remoteStream, nil //nolint:nilerr
	}

	return &teeProxy{
		ctx:          ctx,
		ds:           ds,
		remoteStream: remoteStream,
		cacheFile:    f,
		cacheReader:  cacheReader,
		localPath:    localPath,
		tmpPath:      tmpPath,
	}, nil
}

type teeProxy struct {
	ctx          context.Context
	ds           model.DataStore
	remoteStream io.ReadCloser
	cacheFile    *os.File
	cacheReader  *os.File
	localPath    string
	tmpPath      string
	mf           *model.MediaFile
	completed    bool
	mu           sync.Mutex
	readOffset   int64
	writeOffset  int64
}

func (t *teeProxy) Seek(offset int64, whence int) (int64, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	var newOffset int64
	switch whence {
	case io.SeekStart:
		newOffset = offset
	case io.SeekCurrent:
		newOffset = t.readOffset + offset
	case io.SeekEnd:
		if t.mf.Size > 0 {
			newOffset = t.mf.Size + offset
		} else {
			return 0, errors.New("cannot seek from end, unknown size")
		}
	default:
		return 0, errors.New("invalid whence")
	}

	if newOffset < 0 {
		return 0, errors.New("negative seek offset")
	}

	// Fast-forward catch up if seeking past what we have downloaded
	if newOffset > t.writeOffset {
		bytesToSkip := newOffset - t.writeOffset
		if t.remoteStream != nil && t.cacheFile != nil {
			copied, err := io.CopyN(t.cacheFile, t.remoteStream, bytesToSkip)
			t.writeOffset += copied
			if err != nil && !errors.Is(err, io.EOF) {
				return t.readOffset, err
			}
		}
	}

	t.readOffset = newOffset
	if t.cacheReader != nil {
		if _, err := t.cacheReader.Seek(t.readOffset, io.SeekStart); err != nil {
			return 0, err
		}
	}

	return t.readOffset, nil
}

func (t *teeProxy) Read(p []byte) (n int, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	// Read from cached bytes if client is behind
	if t.readOffset < t.writeOffset {
		available := t.writeOffset - t.readOffset
		toRead := int64(len(p))
		if available < toRead {
			toRead = available
		}

		if t.cacheReader != nil {
			n, err = t.cacheReader.Read(p[:toRead])
			t.readOffset += int64(n)
			return n, err
		}
	}

	// Read from remote stream
	n, err = t.remoteStream.Read(p)
	if n > 0 {
		t.readOffset += int64(n)
		t.writeOffset += int64(n)
		if t.cacheFile != nil {
			if t.writeOffset > 2*1024*1024*1024 {
				log.Warn(t.ctx, "Federation proxy cache exceeded 2GB hard cap, aborting cache write")
				t.cacheFile.Close()
				t.cacheReader.Close()
				os.Remove(t.tmpPath)
				t.cacheFile = nil // Stop caching
				t.cacheReader = nil
			} else {
				if _, writeErr := t.cacheFile.Write(p[:n]); writeErr != nil {
					log.Warn(t.ctx, "Failed to write to federation cache file", writeErr)
					t.cacheFile.Close()
					t.cacheReader.Close()
					os.Remove(t.tmpPath)
					t.cacheFile = nil // Stop caching
					t.cacheReader = nil
				}
			}
		}
	}

	if err == io.EOF {
		t.finishCachingLocked()
	}

	return n, err
}

func (t *teeProxy) Close() error {
	var err error
	if t.remoteStream != nil {
		err = t.remoteStream.Close()
	}

	t.mu.Lock()
	if t.cacheFile != nil && !t.completed {
		t.cacheFile.Close()
		t.cacheReader.Close()
		os.Remove(t.tmpPath) // Incomplete download, discard cache
		t.cacheFile = nil
		t.cacheReader = nil
	}
	t.mu.Unlock()

	return err
}

func (t *teeProxy) finishCachingLocked() {
	if t.completed || t.cacheFile == nil {
		return
	}
	t.completed = true
	t.cacheFile.Close()
	if t.cacheReader != nil {
		t.cacheReader.Close()
	}

	if err := os.Rename(t.tmpPath, t.localPath); err != nil {
		log.Error(t.ctx, "Failed to rename cached file", err)
		return
	}

	if t.mf != nil {
		log.Info(t.ctx, "Finished proxying federated track, updating MediaFile path", "title", t.mf.Title)

		// Update the MediaFile to point to the local cache path
		t.mf.Path = t.localPath
		if err := t.ds.MediaFile(t.ctx).Put(t.mf); err != nil {
			log.Error(t.ctx, "Failed to update MediaFile path after federation caching", err)
		}
	} else {
		log.Info(t.ctx, "Finished caching federated artwork", "path", t.localPath)
	}

	// Trigger cache eviction async
	go PruneProxyCache(context.Background(), t.ds)
}

var (
	pruneMu       sync.Mutex
	lastPruneTime time.Time
)

// PruneProxyCache checks the total size of the federation proxy cache and evicts
// oldest files if the size limit is exceeded. It also deletes stale incomplete (.tmp) files.
func PruneProxyCache(ctx context.Context, ds model.DataStore) {
	if !pruneMu.TryLock() {
		return
	}
	defer pruneMu.Unlock()

	// Only run prune at most once every 5 minutes
	if time.Since(lastPruneTime) < 5*time.Minute {
		return
	}
	lastPruneTime = time.Now()

	limitBytes, err := humanize.ParseBytes(conf.Server.FederationCacheSize)
	if err != nil {
		log.Error(ctx, "Invalid FederationCacheSize configuration, skipping eviction", "error", err)
		return
	}

	cacheDir := filepath.Join(conf.Server.CacheFolder.MustPath(), "federation_proxy")
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		return
	}

	type fileStat struct {
		path    string
		size    int64
		modTime time.Time
		isTmp   bool
	}

	var files []fileStat
	var totalSize int64

	now := time.Now()
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}

		path := filepath.Join(cacheDir, entry.Name())
		isTmp := strings.HasSuffix(entry.Name(), ".tmp")

		// Remove .tmp files older than 24 hours
		if isTmp {
			if now.Sub(info.ModTime()) > 24*time.Hour {
				os.Remove(path)
			}
			continue
		}

		size := info.Size()
		totalSize += size
		files = append(files, fileStat{
			path:    path,
			size:    size,
			modTime: info.ModTime(),
			isTmp:   isTmp,
		})
	}

	if totalSize <= int64(limitBytes) {
		return
	}

	// Sort files by ModTime, oldest first
	sort.Slice(files, func(i, j int) bool {
		return files[i].modTime.Before(files[j].modTime)
	})

	// Delete oldest files until we are under the limit
	for _, f := range files {
		if totalSize <= int64(limitBytes) {
			break
		}

		if err := os.Remove(f.path); err == nil {
			totalSize -= f.size
			log.Debug(ctx, "Evicted federated cache file", "path", f.path, "freed", humanize.Bytes(uint64(f.size)))

			// Reset the MediaFile Path if it was a track
			filename := filepath.Base(f.path)
			if !strings.HasPrefix(filename, "art_") {
				mfs, err := ds.MediaFile(ctx).GetAll(model.QueryOptions{
					Filters: sq.Eq{"media_file.path": f.path},
				})
				if err == nil && len(mfs) > 0 {
					mf := mfs[0]
					if mf.FederatedServerID != nil {
						remoteID := strings.TrimPrefix(mf.ID, *mf.FederatedServerID+"-")
						mf.Path = "federation://" + *mf.FederatedServerID + "/" + remoteID
						_ = ds.MediaFile(ctx).Put(&mf)
					}
				}
			}
		}
	}
}
