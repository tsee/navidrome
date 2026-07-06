package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/navidrome/navidrome/db"
	"github.com/navidrome/navidrome/federation"
	"github.com/navidrome/navidrome/model"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Federation E2E Harness", func() {
	BeforeEach(func() {
		setupTestDB()
	})

	It("can reach the remote mock server", func() {
		remoteMux.HandleFunc("/rest/ping.view", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"subsonic-response": map[string]any{
					"status":  "ok",
					"version": "1.16.1",
				},
			})
		})

		resp, err := http.Get(remoteServer.URL + "/rest/ping.view?u=test&p=test&v=1.16.1&c=test&f=json")
		Expect(err).ToNot(HaveOccurred())
		defer resp.Body.Close()

		Expect(resp.StatusCode).To(Equal(http.StatusOK))

		var result map[string]any
		err = json.NewDecoder(resp.Body).Decode(&result)
		Expect(err).ToNot(HaveOccurred())

		subsonicResp := result["subsonic-response"].(map[string]any)
		Expect(subsonicResp["status"]).To(Equal("ok"))
	})

	It("can run a SyncJob to fetch remote artists and tracks via /changes", func() {
		// Mock API endpoints
		remoteMux.HandleFunc("/rest/ping.view", func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"subsonic-response": map[string]any{"status": "ok", "version": "1.16.1"}})
		})

		callCount := 0
		remoteMux.HandleFunc("/rest/getFederationChanges.view", func(w http.ResponseWriter, r *http.Request) {
			cursor := r.URL.Query().Get("cursor")
			fmt.Println("getFederationChanges called with cursor:", cursor)
			if cursor == "0" && callCount == 0 {
				callCount++
				_ = json.NewEncoder(w).Encode(map[string]any{
					"nextCursor": 100,
					"upserts": map[string]any{
						"artists": []map[string]any{{"id": "artist-1", "name": "Remote Artist"}},
						"albums":  []map[string]any{{"id": "album-1", "name": "Remote Album", "artistId": "artist-1"}},
						"tracks":  []map[string]any{{"id": "song-1", "title": "Remote Song", "albumId": "album-1", "artistId": "artist-1"}},
					},
					"deletions": map[string]any{},
				})
			} else {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"nextCursor": 100,
					"upserts":    map[string]any{},
					"deletions":  map[string]any{},
				})
			}
		})

		server := &model.FederatedServer{
			ID:       "test-server",
			Name:     "Test Server",
			URL:      remoteServer.URL,
			Username: "test",
			Token:    "test",
			Enabled:  true,
		}
		Expect(ds.RealDS.FederatedServer(ctx).Put(server)).To(Succeed())

		job := federation.NewSyncJob(ds.RealDS, server)
		err := job.Run(ctx)
		Expect(err).ToNot(HaveOccurred())

		// Verify artist
		var artistID string
		var artistFedID string
		err = db.Db().QueryRowContext(ctx, "SELECT id, federated_server_id FROM artist WHERE name = ?", "Remote Artist").Scan(&artistID, &artistFedID)
		Expect(err).ToNot(HaveOccurred())
		Expect(artistFedID).To(Equal(server.ID))

		// Verify virtual library exists
		var libID int
		var libPath string
		err = db.Db().QueryRowContext(ctx, "SELECT id, path FROM library WHERE name = ?", "Federated - Test Server").Scan(&libID, &libPath)
		Expect(err).ToNot(HaveOccurred())
		Expect(libPath).To(Equal("federation://test-server"))

		// Verify album
		var albumID string
		var albumLibID int
		err = db.Db().QueryRowContext(ctx, "SELECT id, library_id FROM album WHERE name = ?", "Remote Album").Scan(&albumID, &albumLibID)
		Expect(err).ToNot(HaveOccurred())
		Expect(albumLibID).To(Equal(libID))

		// Verify track
		var trackID string
		var trackFedID string
		var trackLibID int
		err = db.Db().QueryRowContext(ctx, "SELECT id, federated_server_id, library_id FROM media_file WHERE title = ?", "Remote Song").Scan(&trackID, &trackFedID, &trackLibID)
		Expect(err).ToNot(HaveOccurred())
		Expect(trackFedID).To(Equal(server.ID))
		Expect(trackLibID).To(Equal(libID))

		// TEST SERVER DISABLEMENT (Purge)
		federation.PurgeFederatedServer(ctx, ds.RealDS, server.ID)

		var count int
		err = db.Db().QueryRowContext(ctx, "SELECT count(*) FROM media_file WHERE federated_server_id = ?", server.ID).Scan(&count)
		Expect(err).ToNot(HaveOccurred())
		Expect(count).To(Equal(0))

		err = db.Db().QueryRowContext(ctx, "SELECT count(*) FROM album WHERE federated_server_id = ?", server.ID).Scan(&count)
		Expect(err).ToNot(HaveOccurred())
		Expect(count).To(Equal(0))

		err = db.Db().QueryRowContext(ctx, "SELECT count(*) FROM artist WHERE federated_server_id = ?", server.ID).Scan(&count)
		Expect(err).ToNot(HaveOccurred())
		Expect(count).To(Equal(0))
	})

	It("does not re-export tracks pulled from other servers", func() {
		// Create a mock library
		lib := model.Library{Name: "Test Lib", Path: "/tmp"}
		Expect(ds.RealDS.Library(ctx).Put(&lib)).To(Succeed())

		// Create a local track
		localTrack := model.MediaFile{ID: "local-track", Title: "Local Track", LibraryID: lib.ID}
		Expect(ds.RealDS.MediaFile(ctx).Put(&localTrack)).To(Succeed())

		// Create a federated server reference
		fedServer := model.FederatedServer{ID: "foreign-server", Name: "Foreign Server", URL: "http://foreign"}
		Expect(ds.RealDS.FederatedServer(ctx).Put(&fedServer)).To(Succeed())

		// Create a federated track
		fedID := "foreign-server"
		fedTrack := model.MediaFile{ID: "fed-track", Title: "Fed Track", LibraryID: lib.ID, FederatedServerID: &fedID}
		Expect(ds.RealDS.MediaFile(ctx).Put(&fedTrack)).To(Succeed())

		// Fetch federation changes from our own server
		w := httptest.NewRecorder()
		r := buildReq(adminUser, "getFederationChanges", "cursor", "0")
		router.ServeHTTP(w, r)

		var changes map[string]any
		Expect(json.Unmarshal(w.Body.Bytes(), &changes)).To(Succeed())

		upserts := changes["upserts"].(map[string]any)
		tracks := upserts["tracks"].([]any)

		// Check the returned tracks
		var foundLocal, foundFed bool
		for _, t := range tracks {
			trackMap := t.(map[string]any)
			if trackMap["id"] == "local-track" {
				foundLocal = true
			}
			if trackMap["id"] == "fed-track" {
				foundFed = true
			}
		}

		Expect(foundLocal).To(BeTrue())
		Expect(foundFed).To(BeFalse())
	})

	It("returns 410 Gone if cursor is older than 30 days", func() {
		w := httptest.NewRecorder()
		r := buildReq(adminUser, "getFederationChanges", "cursor", "1")
		router.ServeHTTP(w, r)
		Expect(w.Code).To(Equal(http.StatusGone))
	})

	It("does not generate tombstones when federated tracks are deleted", func() {
		// Create a mock library
		lib := model.Library{Name: "Test Lib 2", Path: "/tmp2"}
		Expect(ds.RealDS.Library(ctx).Put(&lib)).To(Succeed())

		localTrack := &model.MediaFile{ID: "local-track", Title: "Local Track", LibraryID: lib.ID}
		err := ds.RealDS.MediaFile(ctx).Put(localTrack)
		Expect(err).To(Succeed())

		serverID := "test-server-3"
		fedServer := model.FederatedServer{ID: serverID, Name: "Test Server 3", URL: "http://foreign"}
		Expect(ds.RealDS.FederatedServer(ctx).Put(&fedServer)).To(Succeed())

		fedTrack := &model.MediaFile{ID: "fed-track", Title: "Fed Track", LibraryID: lib.ID, FederatedServerID: &serverID}
		err = ds.RealDS.MediaFile(ctx).Put(fedTrack)
		Expect(err).To(Succeed())

		// Delete the local track and the federated track
		err = ds.RealDS.MediaFile(ctx).Delete("local-track")
		Expect(err).To(Succeed())

		err = ds.RealDS.MediaFile(ctx).Delete("fed-track")
		Expect(err).To(Succeed())

		// Fetch changes to see tombstones
		w := httptest.NewRecorder()
		r := buildReq(adminUser, "getFederationChanges", "cursor", "0")
		router.ServeHTTP(w, r)

		var changes map[string]any
		Expect(json.Unmarshal(w.Body.Bytes(), &changes)).To(Succeed())

		deletions := changes["deletions"].(map[string]any)
		var tracks []any
		if deletions["tracks"] != nil {
			tracks = deletions["tracks"].([]any)
		}

		// Should ONLY contain localTrack
		var foundLocal, foundFed bool
		for _, t := range tracks {
			id := t.(string)
			if id == "local-track" {
				foundLocal = true
			}
			if id == "fed-track" {
				foundFed = true
			}
		}

		Expect(foundLocal).To(BeTrue())
		Expect(foundFed).To(BeFalse())
	})
})
